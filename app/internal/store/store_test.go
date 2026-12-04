package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	return New(t.TempDir())
}

// gitDo 在 dir 里跑一条 git 命令，失败即终止用例。
func gitDo(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v 失败: %v\n%s", args, err, out)
	}
}

func TestCardsEmptyWhenMissing(t *testing.T) {
	cards, err := newStore(t).Cards()
	if err != nil {
		t.Fatalf("没有文件时不该报错: %v", err)
	}
	if len(cards) != 0 {
		t.Fatalf("初始应为空，实际 %d 张", len(cards))
	}
}

func TestAddCardDeduplicatesByPath(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()

	first, created, err := s.AddCard(dir)
	if err != nil || !created {
		t.Fatalf("首次添加应新建: %v %v", created, err)
	}
	second, created, err := s.AddCard(filepath.Clean(dir))
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("同一路径第二次添加不该新建")
	}
	if second.ID != first.ID {
		t.Fatalf("同一路径应返回同一张卡: %s vs %s", first.ID, second.ID)
	}
	cards, _ := s.Cards()
	if len(cards) != 1 {
		t.Fatalf("去重后应只有 1 张，实际 %d", len(cards))
	}
}

func TestAddCardResolvesReportDirCollision(t *testing.T) {
	s := newStore(t)
	parent := t.TempDir()
	a := filepath.Join(parent, "tools", "alpha")
	b := filepath.Join(parent, "other", "alpha")
	for _, d := range []string{a, b} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cardA, _, err := s.AddCard(a)
	if err != nil {
		t.Fatal(err)
	}
	cardB, _, err := s.AddCard(b)
	if err != nil {
		t.Fatal(err)
	}
	if cardA.ReportDir == cardB.ReportDir {
		t.Fatalf("同名仓库目录必须区分，都是 %q", cardA.ReportDir)
	}
	if cardA.ReportDir != "alpha" {
		t.Fatalf("第一张卡用纯目录名，实际 %q", cardA.ReportDir)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	s := newStore(t)
	want := Settings{
		BaseURL:         "https://api.deepseek.com",
		Model:           "deepseek-chat",
		IncludeWorktree: true,
	}
	if err := s.SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != want.Model || got.BaseURL != want.BaseURL || !got.IncludeWorktree {
		t.Fatalf("设置回读不一致: %+v", got)
	}
}

func TestAddCardReadsRepoEmail(t *testing.T) {
	dir := t.TempDir()
	gitDo(t, dir, "init")
	gitDo(t, dir, "config", "user.email", "me@example.com")

	card, created, err := newStore(t).AddCard(dir)
	if err != nil || !created {
		t.Fatalf("添加失败: %v %v", created, err)
	}
	if len(card.AuthorEmails) != 1 || card.AuthorEmails[0] != "me@example.com" {
		t.Fatalf("新卡片应自动带上仓库邮箱，实际 %v", card.AuthorEmails)
	}
}

func TestAddCardWithoutEmailLeavesItEmpty(t *testing.T) {
	card, _, err := newStore(t).AddCard(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(card.AuthorEmails) != 0 {
		t.Fatalf("非 git 目录应留空而不是报错，实际 %v", card.AuthorEmails)
	}
}

func TestRemoveCard(t *testing.T) {
	s := newStore(t)
	card, _, err := s.AddCard(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveCard(card.ID); err != nil {
		t.Fatal(err)
	}
	if cards, _ := s.Cards(); len(cards) != 0 {
		t.Fatalf("删除后应为空，实际 %d", len(cards))
	}
}

func TestSaveSettingsKeepsAPIKeyFlag(t *testing.T) {
	s := newStore(t)
	if err := s.SaveAPIKey("sk-real"); err != nil {
		t.Fatal(err)
	}
	set, err := s.Settings()
	if err != nil {
		t.Fatal(err)
	}
	set.Model = "deepseek-reasoner"
	set.APIKeyConfigured = false // 界面上不传这个字段，等同零值
	if err := s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	got, err := s.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if !got.APIKeyConfigured {
		t.Fatalf("保存设置把密钥状态清掉了")
	}
	if got.Model != "deepseek-reasoner" {
		t.Fatalf("model = %q", got.Model)
	}
}

// 旧版本配置文件没有代理字段时，读出的代理模式要补默认值 auto。
func TestSettingsProxyDefaults(t *testing.T) {
	root := t.TempDir()
	legacy := `{"provider":"DeepSeek","baseUrl":"https://api.deepseek.com","model":"deepseek-chat","closeAction":"exit"}`
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("写入旧配置：%v", err)
	}

	got, err := New(root).Settings()
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if got.ProxyMode != "auto" {
		t.Fatalf("旧配置读出的 ProxyMode = %q，want auto", got.ProxyMode)
	}

	// 配置文件不存在时同样默认 auto
	got, err = New(t.TempDir()).Settings()
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if got.ProxyMode != "auto" {
		t.Fatalf("默认 ProxyMode = %q，want auto", got.ProxyMode)
	}
}
