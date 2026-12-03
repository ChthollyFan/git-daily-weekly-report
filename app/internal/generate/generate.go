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
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

// ErrBusy 表示已经有一次生成在跑，同一时间只允许一个。
var ErrBusy = errors.New("正在生成中，请等当前任务结束")

// ProgressFunc 是四步进度的回调，step 从 1 到 4。
type ProgressFunc func(step int, label string)

// Service 把采集、拼提示词、调模型、落盘串成一次生成。
type Service struct {
	store  *store.Store
	gen    plugin.Generator
	style  func() (string, error)
	mu     sync.Mutex
	cancel context.CancelFunc
	busy   bool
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

// Generate 生成一份报告并落盘；失败时不会留下半截文件。
func (s *Service) Generate(
	ctx context.Context,
	card store.Card,
	kind collect.Kind,
	date time.Time,
	progress ProgressFunc,
) (store.Report, error) {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return store.Report{}, ErrBusy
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
		return store.Report{}, err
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
		return store.Report{}, err
	}

	// 第二步：从技能仓库读风格规则与用户偏好。
	step(2, "读取风格规则")
	style, prefs, err := s.loadRules()
	if err != nil {
		return store.Report{}, err
	}

	// 第三步：拼提示词并调用模型。
	step(3, "调用模型生成")
	key, err := s.store.LoadAPIKey()
	if err != nil {
		return store.Report{}, err
	}
	msgs := prompt.Build(prompt.Input{
		Kind:        kind,
		Range:       rng,
		RepoName:    card.Name,
		Style:       style,
		Preferences: prefs,
		Commits:     collected.Commits,
		Worktree:    collected.Worktree,
	})
	text, err := s.gen.Complete(runCtx, llm.Request{
		BaseURL:  set.BaseURL,
		APIKey:   key,
		Model:    set.Model,
		Messages: msgs,
	})
	if err != nil {
		return store.Report{}, err
	}
	if err := runCtx.Err(); err != nil {
		return store.Report{}, err
	}

	// 第四步：写盘前再确认一次没被取消，然后原子写入。
	step(4, "写入存档")
	if err := runCtx.Err(); err != nil {
		return store.Report{}, err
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
		return store.Report{}, err
	}
	return rec, nil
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
