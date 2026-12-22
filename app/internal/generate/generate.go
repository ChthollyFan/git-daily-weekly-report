package generate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/llm"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/plugin"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/prompt"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/session"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

// ErrBusy 表示已经有一次生成在跑，同一时间只允许一个。
var ErrBusy = errors.New("正在生成中，请等当前任务结束")

// ProgressFunc 是四步进度的回调，step 从 1 到 4。
type ProgressFunc func(step int, label string)

// Result 是一次生成的结果：报告本身加上会话读取过程中可降级处理的警告。
// Warnings 只用于提示，不影响报告已生成成功这一事实。
type Result struct {
	Report   store.Report
	Warnings []string
}

// Service 把采集、拼提示词、调模型、落盘串成一次生成。
type Service struct {
	store    *store.Store
	gen      plugin.Generator
	style    func() (string, error)
	sessions *session.Registry
	// sessionGate 返回「Agent 会话总结」插件当前是否启用；未注入时视为启用，便于测试。
	sessionGate func() bool
	mu          sync.Mutex
	cancel      context.CancelFunc
	busy        bool
}

// NewService 构造生成服务；插件不传时用内置实现。
func NewService(st *store.Store, gen plugin.Generator) *Service {
	if gen == nil {
		gen = plugin.Default{}
	}
	return &Service{store: st, gen: gen}
}

/**
 * @brief 注入风格来源
 * @param fn 返回当前应生效的风格正文
 * @note 由上层决定「插件风格还是应用自带风格」，生成链路只取文字；
 *       未注入时退回读应用自带的那份，行为与插件化之前一致
 */
func (s *Service) SetStyleResolver(fn func() (string, error)) {
	s.style = fn
}

/**
 * @brief 注入会话来源与插件启用判断
 * @param reg 会话来源注册表；nil 表示不采集会话
 * @param pluginEnabled 返回「Agent 会话总结」插件是否启用；nil 时视为启用
 * @note 只有插件启用时才读来源开关与文件，插件移除后生成链路完全退回仅 Git
 */
func (s *Service) SetSessionSources(reg *session.Registry, pluginEnabled func() bool) {
	s.sessions = reg
	s.sessionGate = pluginEnabled
}

/**
 * @brief 解析某个会话来源当前是否开启
 * @param st 应用存储
 * @param src 会话来源
 * @return true 表示应读取该来源的会话
 * @note 保存过的开关优先；文件缺失或损坏时回退来源默认值，不一致只影响读取不阻断生成
 */
func SessionSourceEnabled(st *store.Store, src session.Source) bool {
	state, err := st.SessionSources()
	if err != nil {
		return src.DefaultEnabled()
	}
	if enabled, ok := state.Sources[src.ID()]; ok {
		return enabled
	}
	return src.DefaultEnabled()
}

// Generate 生成一份报告并落盘；失败时不会留下半截文件。
func (s *Service) Generate(
	ctx context.Context,
	card store.Card,
	kind collect.Kind,
	date time.Time,
	progress ProgressFunc,
) (Result, error) {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return Result{}, ErrBusy
	}
	s.busy = true
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.mu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		s.busy = false
		s.cancel = nil
		s.mu.Unlock()
	}()

	step := func(n int, label string) {
		if progress != nil {
			progress(n, label)
		}
	}

	// 先读设置：工作区改动采不采由设置里的开关决定，采集之前就要拿到。
	set, err := s.store.Settings()
	if err != nil {
		return Result{}, err
	}

	// 第一步：采集提交；非 git 目录在这里就失败。
	step(1, "采集 Git 提交")
	rng := collect.ResolveRange(kind, date, 7)
	collected, err := collect.Collect(runCtx, collect.Options{
		RepoPath:        card.Path,
		Range:           rng,
		BranchScope:     card.BranchScope,
		AuthorEmails:    card.AuthorEmails,
		IncludeWorktree: set.IncludeWorktree,
	})
	if err != nil {
		return Result{}, err
	}

	// 会话采集挂在 Git 采集之后、拼提示词之前；任何单个来源失败都只转成警告。
	sessions, warnings, err := s.collectSessions(runCtx, card.Path, rng)
	if err != nil {
		return Result{}, err
	}

	// 第二步：从技能仓库读风格规则与用户偏好。
	step(2, "读取风格规则")
	style, prefs, err := s.loadRules()
	if err != nil {
		return Result{}, err
	}

	// 第三步：拼提示词并调用模型。
	step(3, "调用模型生成")
	key, err := s.store.LoadAPIKey()
	if err != nil {
		return Result{}, err
	}
	msgs := prompt.Build(prompt.Input{
		Kind:        kind,
		Range:       rng,
		RepoName:    card.Name,
		Style:       style,
		Preferences: prefs,
		Commits:     collected.Commits,
		Worktree:    collected.Worktree,
		Sessions:    sessions,
	})
	text, err := s.gen.Complete(runCtx, llm.Request{
		BaseURL:  set.BaseURL,
		APIKey:   key,
		Model:    set.Model,
		Messages: msgs,
	})
	if err != nil {
		return Result{}, err
	}
	if err := runCtx.Err(); err != nil {
		return Result{}, err
	}

	// 第四步：写盘前再确认一次没被取消，然后原子写入。
	step(4, "写入存档")
	if err := runCtx.Err(); err != nil {
		return Result{}, err
	}
	rec := store.Report{
		Date:        rng.End.Format("2006-01-02"),
		Kind:        string(kind),
		CardID:      card.ID,
		Repo:        card.Name,
		Branch:      collected.Branch,
		Model:       s.gen.Name(),
		GeneratedAt: time.Now().Format(time.RFC3339),
		Body:        prompt.Normalize(text),
	}
	if _, err := s.store.WriteReport(card.ReportDir, rec); err != nil {
		return Result{}, err
	}
	return Result{Report: rec, Warnings: warnings}, nil
}

// collectSessions 按插件启用状态逐来源采集会话，坏会话与来源级失败都转成警告。
func (s *Service) collectSessions(ctx context.Context, repoPath string, rng collect.DateRange) ([]session.Session, []string, error) {
	if s.sessions == nil || (s.sessionGate != nil && !s.sessionGate()) {
		return nil, nil, nil
	}
	var sessions []session.Session
	var warnings []string
	for _, src := range s.sessions.All() {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if !SessionSourceEnabled(s.store, src) {
			continue
		}
		res, err := src.Collect(ctx, repoPath, rng)
		if err != nil {
			// 取消要如实打断生成，不能当成可忽略的读取失败。
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, nil, ctxErr
			}
			warnings = append(warnings, fmt.Sprintf("%s 读取失败：%s", src.Name(), err.Error()))
			continue
		}
		sessions = append(sessions, res.Sessions...)
		for _, failure := range res.Failures {
			warnings = append(warnings, formatSessionFailure(src.Name(), failure))
		}
	}
	return sessions, warnings, nil
}

// formatSessionFailure 把一次会话级失败整理成界面与日志可直接展示的短警告。
func formatSessionFailure(sourceName string, failure session.Failure) string {
	if failure.SessionID != "" {
		return fmt.Sprintf("%s 会话 %s 读取失败：%s", sourceName, failure.SessionID, failure.Reason)
	}
	if failure.Path != "" {
		return fmt.Sprintf("%s 读取失败（%s）：%s", sourceName, failure.Path, failure.Reason)
	}
	return fmt.Sprintf("%s 读取失败：%s", sourceName, failure.Reason)
}

// IsBusy 报告当前是否有生成任务在跑；退出应用前用它决定要不要先问一句。
func (s *Service) IsBusy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy
}

// Cancel 取消正在进行的生成；没有任务时是空操作。
func (s *Service) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

/**
 * @brief 读取风格规则与用户偏好
 * @return 风格正文、偏好正文、错误
 * @note 风格随程序内置，首次运行写到数据目录，之后以磁盘那份为准；不再依赖技能仓库
 */
func (s *Service) loadRules() (string, string, error) {
	// 有注入就按注入的来源取（可能来自插件），否则退回应用自带的那份。
	var style string
	var err error
	if s.style != nil {
		style, err = s.style()
	} else {
		style, err = s.store.ReadStyle(prompt.DefaultStyle)
	}
	if err != nil {
		return "", "", fmt.Errorf("读取风格规则失败: %w", err)
	}
	// 偏好是可选材料，不存在就当没有。
	prefsPath := filepath.Join(filepath.Dir(s.store.Root()), "preferences.md")
	prefs, _ := os.ReadFile(prefsPath)
	return style, string(prefs), nil
}
