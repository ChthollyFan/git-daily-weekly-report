package generate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/llm"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/session"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

// fakeGen 记录被调用的次数与最后一次的 user 消息，方便断言。
type fakeGen struct {
	calls int
	last  string
	reply string
	err   error
}

func (f *fakeGen) Name() string { return "fake" }

func (f *fakeGen) Complete(ctx context.Context, req llm.Request) (string, error) {
	f.calls++
	if n := len(req.Messages); n > 0 {
		f.last = req.Messages[n-1].Content
	}
	if f.err != nil {
		return "", f.err
	}
	return f.reply, nil
}

// gitRepo 造一个带一条提交的临时仓库。
func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "me@example.com"},
		{"config", "user.name", "Me"},
		{"commit", "-q", "--allow-empty", "-m", "feat: 接通生成链路"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败: %v %s", args, err, out)
		}
	}
	return dir
}

// newService 造一个已配置好的服务。
func newService(t *testing.T, gen *fakeGen) (*Service, *store.Store, store.Card) {
	t.Helper()
	dataDir := filepath.Join(t.TempDir(), "app")
	st := store.New(dataDir)
	card, _, err := st.AddCard(gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSettings(store.Settings{
		BaseURL: "http://unused",
		Model:   "test-model",
	}); err != nil {
		t.Fatal(err)
	}
	// 生成第三步要读密钥，测试里存一个假的即可。
	if err := st.SaveAPIKey("test-key"); err != nil {
		t.Fatal(err)
	}
	return NewService(st, gen), st, card
}

func TestGenerateWritesReportAndReportsProgress(t *testing.T) {
	gen := &fakeGen{reply: "今日工作总结\n1、完成采集层对接。\n2、补齐生成编排。"}
	svc, st, card := newService(t, gen)

	var steps []int
	progress := func(step int, label string) { steps = append(steps, step) }

	// 临时仓库的提交时间就是现在，区间必须覆盖今天才采得到。
	day := time.Now()
	res, err := svc.Generate(context.Background(), card, collect.KindDaily, day, progress)
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	rec := res.Report
	if rec.Kind != "daily" || rec.Date != day.Format("2006-01-02") {
		t.Fatalf("元数据不对: %+v", rec)
	}
	if !strings.Contains(rec.Body, "今日工作总结") {
		t.Fatalf("正文没落进去: %q", rec.Body)
	}
	if gen.calls != 1 {
		t.Fatalf("模型应被调用一次，实际 %d", gen.calls)
	}
	if !strings.Contains(gen.last, "接通生成链路") {
		t.Fatal("提示词里应带上提交内容")
	}
	if len(steps) != 4 {
		t.Fatalf("应有四步进度，实际 %v", steps)
	}

	want := st.ReportPath(card.ReportDir, day.Format("2006-01-02"), "daily")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("报告文件没生成: %v", err)
	}
	got, err := store.ReadReport(want)
	if err != nil || !strings.Contains(got.Body, "补齐生成编排") {
		t.Fatalf("读回不一致: %v %q", err, got.Body)
	}
}

func TestGenerateRejectsNonGitDir(t *testing.T) {
	gen := &fakeGen{reply: "x"}
	svc, _, card := newService(t, gen)
	card.Path = t.TempDir()

	if _, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil); err == nil {
		t.Fatal("非 git 目录应在第一步就失败")
	}
	if gen.calls != 0 {
		t.Fatal("失败时不该调用模型")
	}
}

func TestGenerateOverwritesSameDay(t *testing.T) {
	gen := &fakeGen{reply: "第一版"}
	svc, st, card := newService(t, gen)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)

	if _, err := svc.Generate(context.Background(), card, collect.KindDaily, day, nil); err != nil {
		t.Fatal(err)
	}
	gen.reply = "第二版"
	if _, err := svc.Generate(context.Background(), card, collect.KindDaily, day, nil); err != nil {
		t.Fatal(err)
	}

	reports, err := st.ListReports(card.ReportDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 {
		t.Fatalf("同日应只有一份报告，实际 %d", len(reports))
	}
	if !strings.Contains(reports[0].Body, "第二版") {
		t.Fatalf("应保留最后一次: %q", reports[0].Body)
	}
}

func TestGenerateUsesBuiltinStyleWhenFileMissing(t *testing.T) {
	gen := &fakeGen{reply: "x"}
	svc, st, card := newService(t, gen)
	// 数据目录里没有任何风格文件时，应回落到内置默认风格并把它写出来，而不是报错
	if _, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil); err != nil {
		t.Fatalf("缺少风格文件时应回落到内置默认风格: %v", err)
	}
	if _, err := os.Stat(st.StylePath()); err != nil {
		t.Fatalf("首次生成应把默认风格写到数据目录: %v", err)
	}
}

func TestGenerateReportsGeneratorError(t *testing.T) {
	gen := &fakeGen{err: errors.New("鉴权失败")}
	svc, _, card := newService(t, gen)

	if _, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil); err == nil {
		t.Fatal("模型报错应向外返回")
	}
}

func TestServiceBusyAndCancel(t *testing.T) {
	block := make(chan struct{})
	gen := &blockingGen{started: make(chan struct{}), release: block}
	st := store.New(filepath.Join(t.TempDir(), "app"))
	card, _, err := st.AddCard(gitRepo(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSettings(store.Settings{BaseURL: "http://u", Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAPIKey("test-key"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, gen)

	var wg sync.WaitGroup
	wg.Add(1)
	done := make(chan error, 1)
	go func() {
		defer wg.Done()
		_, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil)
		done <- err
	}()

	<-gen.started
	if _, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("并发时应返回 ErrBusy，实际 %v", err)
	}

	svc.Cancel()
	close(block)
	wg.Wait()

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后应返回 context.Canceled，实际 %v", err)
	}
}

// blockingGen 卡在 Complete 里，直到测试放行，用来验证并发与取消。
type blockingGen struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingGen) Name() string { return "blocking" }

func (b *blockingGen) Complete(ctx context.Context, req llm.Request) (string, error) {
	close(b.started)
	select {
	case <-b.release:
		return "ok", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// fakeSessionSource 是可控的会话来源，记录是否被调用与收到的仓库、日期范围。
type fakeSessionSource struct {
	id             string
	name           string
	defaultEnabled bool
	res            session.Result
	err            error
	calls          int
	lastRepo       string
	lastRange      collect.DateRange
	started        chan struct{}
}

func (f *fakeSessionSource) ID() string { return f.id }
func (f *fakeSessionSource) Name() string {
	if f.name != "" {
		return f.name
	}
	return f.id
}
func (f *fakeSessionSource) Summary() string      { return "测试用会话来源" }
func (f *fakeSessionSource) DefaultEnabled() bool { return f.defaultEnabled }
func (f *fakeSessionSource) Status() session.Status {
	return session.Status{Path: "/tmp/sessions", Available: true}
}
func (f *fakeSessionSource) Collect(ctx context.Context, repoPath string, dates collect.DateRange) (session.Result, error) {
	f.calls++
	f.lastRepo = repoPath
	f.lastRange = dates
	if f.started != nil {
		close(f.started)
		<-ctx.Done()
		return session.Result{}, ctx.Err()
	}
	return f.res, f.err
}

// TestGenerateMergesSessionsAndWarnings 验证默认开启的来源会把会话正文交给提示词，会话级失败只转警告。
func TestGenerateMergesSessionsAndWarnings(t *testing.T) {
	gen := &fakeGen{reply: "今日工作总结"}
	svc, _, card := newService(t, gen)
	src := &fakeSessionSource{
		id:             "fake",
		name:           "测试来源",
		defaultEnabled: true,
		res: session.Result{
			Sessions: []session.Session{{
				ID:    "s1",
				Start: time.Now(),
				End:   time.Now(),
				Messages: []session.Message{
					{Role: session.RoleUser, Text: "今天只跑了一轮测试", Time: time.Now()},
				},
			}},
			Failures: []session.Failure{{SessionID: "bad-1", Reason: "文件损坏"}},
		},
	}
	svc.SetSessionSources(session.NewRegistry(src), nil)

	day := time.Now()
	res, err := svc.Generate(context.Background(), card, collect.KindDaily, day, nil)
	if err != nil {
		t.Fatalf("有警告不应阻断生成: %v", err)
	}
	if src.calls != 1 {
		t.Fatalf("来源应被读取一次，实际 %d", src.calls)
	}
	if src.lastRepo != card.Path {
		t.Fatalf("应传入卡片仓库路径，实际 %q", src.lastRepo)
	}
	wantRange := collect.ResolveRange(collect.KindDaily, day, 7)
	if src.lastRange != wantRange {
		t.Fatalf("日期范围应与 Git 采集一致，实际 %+v", src.lastRange)
	}
	if !strings.Contains(gen.last, "会话记录：") || !strings.Contains(gen.last, "用户：今天只跑了一轮测试") {
		t.Fatalf("提示词里应包含会话正文: %s", gen.last)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "bad-1") || !strings.Contains(res.Warnings[0], "文件损坏") {
		t.Fatalf("坏会话应转成一条警告，实际 %v", res.Warnings)
	}
}

// TestGenerateSkipsSessionsWhenPluginDisabled 验证插件关闭时完全不读来源。
func TestGenerateSkipsSessionsWhenPluginDisabled(t *testing.T) {
	gen := &fakeGen{reply: "x"}
	svc, _, card := newService(t, gen)
	src := &fakeSessionSource{id: "fake", defaultEnabled: true}
	svc.SetSessionSources(session.NewRegistry(src), func() bool { return false })

	res, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if src.calls != 0 || len(res.Warnings) != 0 {
		t.Fatalf("插件关闭不应读来源或报警告: calls=%d warnings=%v", src.calls, res.Warnings)
	}
	if strings.Contains(gen.last, "会话记录：") {
		t.Fatal("插件关闭时提示词里不应出现会话段")
	}
}

// TestGenerateSkipsSourceWhenExplicitlyDisabled 验证来源开关显式关闭后不再读取。
func TestGenerateSkipsSourceWhenExplicitlyDisabled(t *testing.T) {
	gen := &fakeGen{reply: "x"}
	svc, st, card := newService(t, gen)
	if err := st.SetSessionSourceEnabled("fake", false); err != nil {
		t.Fatal(err)
	}
	src := &fakeSessionSource{id: "fake", defaultEnabled: true}
	svc.SetSessionSources(session.NewRegistry(src), nil)

	if _, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if src.calls != 0 {
		t.Fatalf("显式关闭的来源不应读取，实际调用 %d 次", src.calls)
	}
}

// TestGenerateWarnsOnSourceError 验证来源级失败降级成警告而不是让整次生成失败。
func TestGenerateWarnsOnSourceError(t *testing.T) {
	gen := &fakeGen{reply: "x"}
	svc, _, card := newService(t, gen)
	src := &fakeSessionSource{id: "fake", name: "测试来源", defaultEnabled: true, err: errors.New("sessions 目录不存在")}
	svc.SetSessionSources(session.NewRegistry(src), nil)

	res, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil)
	if err != nil {
		t.Fatalf("来源失败不应阻断生成: %v", err)
	}
	if gen.calls != 1 {
		t.Fatalf("仍应调用模型生成报告，实际 %d", gen.calls)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "测试来源 读取失败") {
		t.Fatalf("来源级失败应转成警告，实际 %v", res.Warnings)
	}
}

// TestGenerateCancelDuringSessionCollect 验证会话采集阶段收到取消时返回取消错误且不调用模型。
func TestGenerateCancelDuringSessionCollect(t *testing.T) {
	gen := &fakeGen{reply: "x"}
	svc, _, card := newService(t, gen)
	src := &fakeSessionSource{id: "fake", defaultEnabled: true, started: make(chan struct{})}
	svc.SetSessionSources(session.NewRegistry(src), nil)

	done := make(chan error, 1)
	go func() {
		_, err := svc.Generate(context.Background(), card, collect.KindDaily, time.Now(), nil)
		done <- err
	}()
	select {
	case <-src.started:
	case <-time.After(2 * time.Second):
		t.Fatal("等待会话来源被调用超时")
	}
	svc.Cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("取消后应返回 context.Canceled，实际 %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("取消后生成未及时返回")
	}
	if gen.calls != 0 {
		t.Fatalf("取消后不应调用模型，实际 %d", gen.calls)
	}
}

// TestSessionSourceEnabledFallsBackToDefault 验证开关缺失或文件损坏时回退来源默认值。
func TestSessionSourceEnabledFallsBackToDefault(t *testing.T) {
	st := store.New(filepath.Join(t.TempDir(), "app"))
	src := &fakeSessionSource{id: "fake", defaultEnabled: true}
	if !SessionSourceEnabled(st, src) {
		t.Fatal("文件缺失时应按默认值开启")
	}
	if err := st.SetSessionSourceEnabled("fake", false); err != nil {
		t.Fatal(err)
	}
	if SessionSourceEnabled(st, src) {
		t.Fatal("保存过的关闭值应优先于默认值")
	}
	if err := os.WriteFile(filepath.Join(st.Root(), "session_sources.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !SessionSourceEnabled(st, src) {
		t.Fatal("文件损坏时应回退来源默认值")
	}
}

// TestFormatSessionFailure 覆盖三种会话失败信息的落点格式。
func TestFormatSessionFailure(t *testing.T) {
	cases := []struct {
		failure session.Failure
		want    string
	}{
		{session.Failure{SessionID: "s1", Reason: "坏帧"}, "DSH 会话 s1 读取失败：坏帧"},
		{session.Failure{Path: "/tmp/x", Reason: "无权限"}, "DSH 读取失败（/tmp/x）：无权限"},
		{session.Failure{Reason: "目录不存在"}, "DSH 读取失败：目录不存在"},
	}
	for _, tc := range cases {
		if got := formatSessionFailure("DSH", tc.failure); got != tc.want {
			t.Fatalf("格式不对: got %q want %q", got, tc.want)
		}
	}
}
