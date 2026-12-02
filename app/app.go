package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/generate"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/prompt"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/update"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App 是前端能调到的全部后端能力，方法名即 JS 侧的 window.go.main.App.<Name>。
type App struct {
	ctx context.Context
	st  *store.Store
	svc *generate.Service
}

/**
 * @brief 打开数据目录并装好生成服务
 * @return 绑定对象；失败时由 main 直接报错退出
 */
func NewApp() (*App, error) {
	st := store.New(dataRoot())
	return &App{st: st, svc: generate.NewService(st, nil)}, nil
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
	f, err := os.OpenFile(filepath.Join(root, "app.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s startup ok version=%s root=%s\n", time.Now().Format(time.RFC3339), Version, root)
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
	date, kind, ok := splitReportID(reportID)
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
func (a *App) SaveSettings(s store.Settings) error { return a.st.SaveSettings(s) }

// HasAPIKey 判断本机是否已保存过可用的密钥。
func (a *App) HasAPIKey() bool { return a.st.HasAPIKey() }

// SetAPIKey 用 DPAPI 加密保存密钥。
func (a *App) SetAPIKey(key string) error { return a.st.SaveAPIKey(key) }

// Generate 同步跑完整条链；进度通过事件推给前端，前端不驱动流程。
func (a *App) Generate(cardID, kind, date string) (store.Report, error) {
	k, err := collect.ParseKind(kind)
	if err != nil {
		return store.Report{}, err
	}
	day, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return store.Report{}, errors.New("日期格式应为 2006-01-02")
	}
	card, ok := a.st.Card(cardID)
	if !ok {
		return store.Report{}, errors.New("卡片不存在")
	}

	rec, err := a.svc.Generate(a.ctx, card, k, day, func(step int, label string) {
		wruntime.EventsEmit(a.ctx, "generation:progress", map[string]any{"step": step, "label": label})
	})
	if err != nil {
		if errors.Is(err, generate.ErrBusy) {
			return store.Report{}, err
		}
		wruntime.EventsEmit(a.ctx, "generation:failed", map[string]any{"message": err.Error()})
		return store.Report{}, err
	}
	wruntime.EventsEmit(a.ctx, "generation:done", map[string]any{
		"cardId": cardID, "kind": string(k), "date": rec.Date,
	})
	return rec, nil
}

// CancelGenerate 取消正在进行的生成。
func (a *App) CancelGenerate() { a.svc.Cancel() }

// PickDirectory 打开系统目录选择框；用户取消时返回空串。
func (a *App) PickDirectory() (string, error) {
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: "选择 Git 仓库目录"})
}

// GetVersion 返回应用版本，界面用来显示「当前版本」。
func (a *App) GetVersion() string { return Version }

// CheckUpdate 查询仓库 Release 里有没有比当前更新的版本。
func (a *App) CheckUpdate() (update.Info, error) {
	return update.NewClient().Check(a.ctx, update.RepoOwner, update.RepoName, Version)
}

/**
 * @brief 下载最新版本并在本进程退出后自动替换重启
 * @return 检查、下载或写脚本失败时返回错误；成功时进程会直接退出，不会返回
 * @note 覆盖正在运行的 exe 在 Windows 上不被允许，只能交给退出后的批处理完成
 */
func (a *App) DownloadAndInstall() error {
	client := update.NewClient()
	info, err := client.Check(a.ctx, update.RepoOwner, update.RepoName, Version)
	if err != nil {
		return err
	}
	if !info.HasUpdate || info.DownloadURL == "" {
		return errors.New("当前已是最新版本")
	}

	dir := filepath.Join(os.TempDir(), "GitReport")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(dir, "GitReport-"+info.Latest+".exe")
	if err := client.Download(a.ctx, info.DownloadURL, dest); err != nil {
		return err
	}
	return update.ApplyAndRestart(dest)
}

// OpenURL 用系统默认浏览器打开链接，只放行 http 与 https。
func (a *App) OpenURL(url string) error {
	trimmed := strings.TrimSpace(url)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return errors.New("只支持打开 http 或 https 链接")
	}
	wruntime.BrowserOpenURL(a.ctx, trimmed)
	return nil
}

// splitReportID 把 2026-12-01-daily 拆成日期与类型。
func splitReportID(id string) (string, string, bool) {
	for _, k := range []string{"daily", "weekly"} {
		if len(id) > len(k)+1 && id[len(id)-len(k)-1:] == "-"+k {
			return id[:len(id)-len(k)-1], k, true
		}
	}
	return "", "", false
}
