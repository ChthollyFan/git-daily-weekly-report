package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/generate"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/notify"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/plugin"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/prompt"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/schedule"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/session"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/tray"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/update"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App 是前端能调到的全部后端能力，方法名即 JS 侧的 window.go.main.App.<Name>。
type App struct {
	ctx     context.Context
	st      *store.Store
	svc     *generate.Service
	plugins *plugin.Registry
	sched   *schedule.Scheduler
	// sessionSources 是会话来源注册表；插件页与生成链路共用同一份解析结果。
	sessionSources *session.Registry

	// queue 是调度任务队列：手动生成优先，计划任务排在其后串行执行。
	queueMu      sync.Mutex
	queue        []schedJob
	queueRunning bool

	// quitting 为真时放行关闭，否则「最小化到托盘」模式下窗口根本退不掉
	quitting bool
	// trayStarted 保证托盘只建一次
	trayStarted bool
}

/**
 * @brief 打开数据目录并装好生成服务
 * @return 绑定对象；失败时由 main 直接报错退出
 */
func NewApp() (*App, error) {
	st := store.New(dataRoot())
	srcs := session.DefaultRegistry()
	a := &App{st: st, svc: generate.NewService(st, nil), plugins: plugin.New(st), sessionSources: srcs}
	// 生成时用哪份风格由插件状态决定，把决定权接到生成服务上。
	a.svc.SetStyleResolver(a.plugins.ResolveStyleContent)
	// 只有「Agent 会话总结」插件启用时才读取会话；插件其余开关与来源开关由生成服务判断。
	a.svc.SetSessionSources(srcs, func() bool { return a.plugins.IsEnabled(plugin.AgentSessionsID) })
	// 调度器只负责判断到点没有，真正怎么跑交给 runScheduled
	a.sched = schedule.New(st, a.runScheduled)
	a.sched.SetPluginEnabled(func() bool { return a.plugins.IsEnabled("schedule") })
	a.sched.SetLogf(a.appendLog)
	return a, nil
}

// dataRoot 返回应用自己的数据目录，与技能的报告存档共用同一个父目录。
func dataRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".git-daily-weekly-report", "app")
	}
	return filepath.Join(home, ".git-daily-weekly-report", "app")
}

/**
 * @brief 保存运行时上下文，并在启动时建好数据目录、留一行启动日志
 * @param ctx 应用生命周期上下文
 * @note 日志用于排查「界面上点了按钮却没有任何落盘痕迹」这类前端与后端脱节的问题
 */
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	root := a.st.Root()
	_ = os.MkdirAll(root, 0o755)
	// 首次启动就把默认风格写进数据目录，用户可以直接打开改；已有内容永不覆盖
	_, _ = a.st.EnsureStyle(prompt.DefaultStyle)
	a.appendLog(fmt.Sprintf("startup ok version=%s root=%s", Version, root))

	// 记下这次在线的时刻，供下次启动判断哪些计划被错过了
	_ = a.st.MarkSchedulesSeen(time.Now())

	// 先把 AppID 与 gitreport:// 回链注册到当前用户，否则系统会静默丢弃通知；
	// IconUri 只认文件路径，所以先把内嵌图标落到数据目录再交出去
	if err := notify.Setup(ensureIconFile()); err != nil {
		a.appendLog("notify setup failed: " + err.Error())
	}

	// 由协议直接拉起时，启动参数里就带着报告路径，等前端就绪后再发事件
	for _, arg := range os.Args[1:] {
		if !strings.HasPrefix(arg, notify.ProtocolScheme+"://") {
			continue
		}
		go func(rawURL string) {
			time.Sleep(1500 * time.Millisecond)
			a.openReportByURL(rawURL)
		}(arg)
	}

	// 设置里要了「最小化到托盘」就得先把图标建起来，否则点 X 之后没处可找
	a.applyCloseAction()

	go a.sched.Run(ctx)
}

// iconPath 返回可执行文件旁边那个通知图标，找不到就返回空串（系统会用默认图标）。
func iconPath() string {
	exe, err := os.Executable()
	if err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "icon.ico")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	// go run 会把 exe 放进临时目录，那里不会有图标，退回仓库里的构建资源，
	// 否则开发期托盘没有图标、通知也拿不到 IconUri。
	dev := filepath.Join("build", "windows", "icon.ico")
	if _, err := os.Stat(dev); err == nil {
		return dev
	}
	return ""
}

/**
 * @brief 决定点关闭按钮时退出还是收进托盘
 * @param ctx 应用生命周期上下文，隐藏窗口要用
 * @return true 表示拦下这次关闭，窗口只是隐藏、进程继续跑
 * @note runtime.Quit 也会再进这个回调，所以必须靠 a.quitting 放行，否则永远退不掉
 */
func (a *App) onBeforeClose(ctx context.Context) bool {
	if a.quitting {
		return false
	}
	if a.closeAction() != store.CloseActionTray {
		return false
	}
	wruntime.WindowHide(ctx)
	return true
}

// closeAction 返回设置里的关闭行为，读不到就按「直接退出」处理，免得应用退不掉。
func (a *App) closeAction() string {
	set, err := a.st.Settings()
	if err != nil || set.CloseAction == "" {
		return store.CloseActionExit
	}
	return set.CloseAction
}

// applyCloseAction 在设置为「最小化到托盘」时把托盘图标建起来，重复调用只建一次。
func (a *App) applyCloseAction() {
	if a.trayStarted || a.closeAction() != store.CloseActionTray {
		return
	}
	a.trayStarted = true

	// 图标直接用编进二进制的那份：打包产物的 exe 旁边没有 icon.ico，
	// 只靠 iconPath() 会读到空字节，托盘就变成一条没有图标的注册项。
	icon := trayIconICO
	if len(icon) == 0 {
		if path := iconPath(); path != "" {
			data, err := os.ReadFile(path)
			if err != nil {
				a.appendLog("tray icon read failed: " + err.Error())
			} else {
				icon = data
			}
		}
	}
	go tray.Run(tray.Hooks{OnShow: a.showWindow, OnQuit: a.requestQuit}, icon, "GitReport")
}

// showWindow 把隐藏起来的主窗口重新亮出来。
func (a *App) showWindow() {
	wruntime.WindowShow(a.ctx)
}

// requestQuit 处理托盘菜单里的退出：生成中先问一句，避免静默打断一次采集。
func (a *App) requestQuit() {
	if !a.svc.IsBusy() {
		a.quitNow()
		return
	}
	go func() {
		res, err := wruntime.MessageDialog(a.ctx, wruntime.MessageDialogOptions{
			Type:          wruntime.QuestionDialog,
			Title:         "正在生成报告",
			Message:       "现在退出会取消这次生成，确定吗？",
			Buttons:       []string{"取消生成并退出", "继续等待"},
			DefaultButton: "继续等待",
			CancelButton:  "继续等待",
		})
		if err != nil {
			a.appendLog("quit confirm failed: " + err.Error())
			return
		}
		if res == "取消生成并退出" {
			a.svc.Cancel()
			a.quitNow()
		}
	}()
}

// quitNow 放行关闭并退出进程。
func (a *App) quitNow() {
	a.quitting = true
	// 退出前先让托盘图标自己摘掉：fyne/systray 只在 Quit 里调 Shell_NotifyIcon(NIM_DELETE)，
	// 进程被直接结束时通知区会留下一个残影，鼠标划过去才消失。
	tray.Quit()
	wruntime.Quit(a.ctx)
}

// onShutdown 是 Wails 的退出钩子，覆盖所有退出路径，兜底把托盘图标摘掉。
func (a *App) onShutdown(ctx context.Context) {
	tray.Quit()
}

// LogError 把前端捕获到的错误追加到启动日志，便于定位界面侧的问题。
func (a *App) LogError(msg string) {
	f, err := os.OpenFile(filepath.Join(a.st.Root(), "app.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s frontend: %s\n", time.Now().Format(time.RFC3339), msg)
}

// ListCards 返回全部卡片。
func (a *App) ListCards() ([]store.Card, error) { return a.st.Cards() }

// AddCard 添加一张卡片；第二个返回值表示是不是新建的。
func (a *App) AddCard(path string) (store.Card, bool, error) { return a.st.AddCard(path) }

// RemoveCard 删除卡片；keepReports 为 true 时保留磁盘上的报告文件。
func (a *App) RemoveCard(id string, keepReports bool) error {
	return a.st.RemoveCardKeepReports(id, keepReports)
}

// ListReports 返回某张卡的全部报告，按日期倒序。
func (a *App) ListReports(cardID string) ([]store.Report, error) {
	card, ok := a.st.Card(cardID)
	if !ok {
		return nil, os.ErrNotExist
	}
	return a.st.ListReports(card.ReportDir)
}

// ReadReport 读一份报告的全文。
func (a *App) ReadReport(cardID, reportID string) (store.Report, error) {
	card, ok := a.st.Card(cardID)
	if !ok {
		return store.Report{}, os.ErrNotExist
	}
	date, kind, ok := store.SplitReportID(reportID)
	if !ok {
		return store.Report{}, errors.New("报告标识格式不对")
	}
	return store.ReadReport(a.st.ReportPath(card.ReportDir, date, kind))
}

// DeleteReport 删掉一份报告文件。
func (a *App) DeleteReport(cardID, reportID string) error {
	return a.st.DeleteReport(cardID, reportID)
}

// GetSettings 读全局设置。
func (a *App) GetSettings() (store.Settings, error) { return a.st.Settings() }

// SaveSettings 覆盖写入全局设置。
func (a *App) SaveSettings(s store.Settings) error {
	if err := a.st.SaveSettings(s); err != nil {
		return err
	}
	// 刚把关闭行为改成最小化到托盘时，托盘图标得当场建出来
	a.applyCloseAction()
	return nil
}

// HasAPIKey 判断本机是否已保存过可用的密钥。
func (a *App) HasAPIKey() bool { return a.st.HasAPIKey() }

// SetAPIKey 用 DPAPI 加密保存密钥。
func (a *App) SetAPIKey(key string) error { return a.st.SaveAPIKey(key) }

// GenerateResult 是生成接口的返回值：把原有报告字段摊平，附带会话读取警告。
// 报告字段保持与原 store.Report 一致，前端已有读取字段不需要改动。
type GenerateResult struct {
	store.Report
	Warnings []string `json:"warnings"`
}

// Generate 同步跑完整条链；进度通过事件推给前端，前端不驱动流程。
func (a *App) Generate(cardID, kind, date string) (GenerateResult, error) {
	k, err := collect.ParseKind(kind)
	if err != nil {
		return GenerateResult{}, err
	}
	day, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return GenerateResult{}, errors.New("日期格式应为 2006-01-02")
	}
	card, ok := a.st.Card(cardID)
	if !ok {
		return GenerateResult{}, errors.New("卡片不存在")
	}

	res, err := a.svc.Generate(a.ctx, card, k, day, func(step int, label string) {
		wruntime.EventsEmit(a.ctx, "generation:progress", map[string]any{"step": step, "label": label})
	})
	if err != nil {
		if errors.Is(err, generate.ErrBusy) {
			return GenerateResult{}, err
		}
		wruntime.EventsEmit(a.ctx, "generation:failed", map[string]any{"message": err.Error()})
		return GenerateResult{}, err
	}
	wruntime.EventsEmit(a.ctx, "generation:done", map[string]any{
		"cardId": cardID, "kind": string(k), "date": res.Report.Date,
	})
	return GenerateResult{Report: res.Report, Warnings: res.Warnings}, nil
}

// CancelGenerate 取消正在进行的生成。
func (a *App) CancelGenerate() { a.svc.Cancel() }

// PluginInfo 是插件中心渲染一行所需的全部信息：描述符加上当前是否已启用。
// 描述符用嵌入而不是命名字段，前端拿到的就是平的 {id,name,summary,icon,enabled}。
type PluginInfo struct {
	plugin.Descriptor
	Enabled bool `json:"enabled"`
}

// ListPlugins 返回全部内置插件及其启用状态。
func (a *App) ListPlugins() []PluginInfo {
	all := a.plugins.All()
	out := make([]PluginInfo, 0, len(all))
	for _, d := range all {
		out = append(out, PluginInfo{Descriptor: d, Enabled: a.plugins.IsEnabled(d.ID)})
	}
	return out
}

// SetPluginEnabled 安装（启用）或移除（关闭）一个插件；移除不会删掉该插件已有的数据文件。
func (a *App) SetPluginEnabled(id string, enabled bool) error {
	return a.plugins.SetEnabled(id, enabled)
}

// SessionSourceInfo 是插件页渲染一个会话来源所需的全部信息。
type SessionSourceInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Enabled   bool   `json:"enabled"`
	Path      string `json:"path"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// ListSessionSources 返回全部会话来源及其开关与实时可用性；前端按此列表动态渲染。
func (a *App) ListSessionSources() []SessionSourceInfo {
	if a.sessionSources == nil {
		return []SessionSourceInfo{}
	}
	all := a.sessionSources.All()
	out := make([]SessionSourceInfo, 0, len(all))
	for _, src := range all {
		status := src.Status()
		out = append(out, SessionSourceInfo{
			ID:        src.ID(),
			Name:      src.Name(),
			Summary:   src.Summary(),
			Enabled:   generate.SessionSourceEnabled(a.st, src),
			Path:      status.Path,
			Available: status.Available,
			Reason:    status.Reason,
		})
	}
	return out
}

/**
 * @brief 设置某个会话来源的开关并立即落盘
 * @param id 来源标识
 * @param enabled true 开启，false 关闭
 * @return 来源不存在或写入失败时返回错误
 * @note 只接受注册表中的来源；移除插件不会清理该文件
 */
func (a *App) SetSessionSourceEnabled(id string, enabled bool) error {
	if a.sessionSources == nil {
		return errors.New("会话来源不存在: " + id)
	}
	if _, ok := a.sessionSources.Get(id); !ok {
		return errors.New("会话来源不存在: " + id)
	}
	return a.st.SetSessionSourceEnabled(id, enabled)
}

/**
 * @brief 取当前生效风格的状态快照
 * @return 来源（plugin/app/default）、正文、文件路径与可选说明
 * @note 界面按来源决定状态条颜色，生成按正文拼提示词
 */
func (a *App) GetStyleState() (plugin.StyleState, error) {
	return a.plugins.StyleState()
}

/**
 * @brief 保存自定义风格插件的那份风格正文
 * @param content 新的风格正文，空串表示清空
 * @return 写入错误
 */
func (a *App) SaveCustomStyle(content string) error {
	return a.plugins.SaveCustomStyle(content)
}

// PickDirectory 打开系统目录选择框；用户取消时返回空串。
func (a *App) PickDirectory() (string, error) {
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: "选择 Git 仓库目录"})
}

// GetVersion 返回应用版本，界面用来显示「当前版本」。
func (a *App) GetVersion() string { return Version }

// CheckUpdate 查询仓库 Release 里有没有比当前更新的版本。
// CheckUpdate 检查是否有新版本；是否走代理、走哪个代理跟随设置。
func (a *App) CheckUpdate() (update.Info, error) {
	client := update.NewClient()
	a.applyProxy(client)
	return client.Check(a.ctx, update.RepoOwner, update.RepoName, Version)
}

// applyProxy 按设置给更新客户端配代理，读取失败按「跟随系统代理」处理，不因此阻断更新。
func (a *App) applyProxy(client *update.Client) {
	set, _ := a.st.Settings()
	client.Proxy = update.ResolveProxy(set.ProxyMode, set.ProxyURL)
}

// GetSystemProxy 返回系统代理地址，未开启时返回空串，供设置页展示当前跟随的代理。
func (a *App) GetSystemProxy() string {
	if u := update.SystemProxyURL(); u != nil {
		return u.String()
	}
	return ""
}

// ProxyProbe 是设置页「测试」按钮的结果：所选方式与直连各测一次，方便对比。
type ProxyProbe struct {
	ViaProxy update.ProbeResult `json:"viaProxy"`
	Direct   update.ProbeResult `json:"direct"`
}

// TestProxy 分别用所选代理与直连探测 GitHub，返回耗时或失败原因供界面显示。
func (a *App) TestProxy(mode, customURL string) ProxyProbe {
	proxy := update.ResolveProxy(mode, customURL)
	return ProxyProbe{
		ViaProxy: update.Probe(a.ctx, proxy, ""),
		Direct:   update.Probe(a.ctx, nil, ""),
	}
}

/**
 * @brief 下载最新版本并在本进程退出后自动替换重启
 * @return 检查、下载或写脚本失败时返回错误；成功时进程会直接退出，不会返回
 * @note 覆盖正在运行的 exe 在 Windows 上不被允许，只能交给退出后的批处理完成
 */
func (a *App) DownloadAndInstall() error {
	client := update.NewClient()
	a.applyProxy(client)
	info, err := client.Check(a.ctx, update.RepoOwner, update.RepoName, Version)
	if err != nil {
		return err
	}
	// 四个入口（API 域名/网页域名 × 代理/直连）逐个试，只要有一个通就能下完
	sources := info.Sources()
	if !info.HasUpdate || len(sources) == 0 {
		return errors.New("当前已是最新版本")
	}

	dir := filepath.Join(os.TempDir(), "GitReport")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(dir, "GitReport-"+info.Latest+".exe")
	// 下载进度转发给前端，界面据此显示已下载字节数
	client.OnProgress = func(done, total int64) {
		wruntime.EventsEmit(a.ctx, "update:progress", map[string]any{"done": done, "total": total})
	}
	if err := client.DownloadFromSources(a.ctx, sources, dest, info.Digest); err != nil {
		return err
	}
	return update.ApplyAndRestart(dest)
}

// validateHTTPURL 只放行 http 与 https 链接，返回去掉首尾空白后的地址。
func validateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", errors.New("只支持打开 http 或 https 链接")
	}
	return trimmed, nil
}

/**
 * @brief 用系统默认浏览器打开链接，只放行 http 与 https
 * @param url 要打开的地址
 * @return 无法拉起浏览器进程时返回错误
 * @note 不走 Wails 的 BrowserOpenURL：它在 Windows 上是同步 ShellExecute，
 * 默认浏览器启动慢时会把整次调用卡住几十秒（界面跟着没反应），
 * 这里只把 rundll32 拉起来就返回，阻塞留在子进程里
 */
func (a *App) OpenURL(url string) error {
	target, err := validateHTTPURL(url)
	if err != nil {
		return err
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
}
