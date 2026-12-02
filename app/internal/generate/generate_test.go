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
	rec, err := svc.Generate(context.Background(), card, collect.KindDaily, day, progress)
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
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
