package plugin

import (
	"os"
	"testing"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/prompt"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

// newStyleRegistry 造一个风格文件已就位的注册表，模拟应用首次启动之后的状态。
func newStyleRegistry(t *testing.T) *Registry {
	t.Helper()
	st := store.New(t.TempDir())
	if _, err := st.EnsureStyle(prompt.DefaultStyle); err != nil {
		t.Fatalf("写入默认风格失败: %v", err)
	}
	return New(st)
}

func TestStyleDefaultWhenNothingChanged(t *testing.T) {
	got, err := newStyleRegistry(t).StyleState()
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != StyleSourceDefault {
		t.Fatalf("没改过任何风格时应回落到内置默认，实际 %q", got.Source)
	}
}

func TestStyleAppWhenAppStyleEdited(t *testing.T) {
	r := newStyleRegistry(t)
	if err := os.WriteFile(r.store.StylePath(), []byte("# 我改过的风格\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := r.StyleState()
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != StyleSourceApp {
		t.Fatalf("改过应用自带风格后应显示应用自带风格，实际 %q", got.Source)
	}
}

func TestStyleAppWhenPluginEnabledButEmpty(t *testing.T) {
	r := newStyleRegistry(t)
	if err := r.SetEnabled("style", true); err != nil {
		t.Fatal(err)
	}
	got, err := r.StyleState()
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != StyleSourceApp {
		t.Fatalf("插件启用但内容为空时应显示应用自带风格，实际 %q", got.Source)
	}
	if got.Note == "" {
		t.Fatal("插件启用但内容为空时要给出说明")
	}
}

func TestStylePluginWhenEnabledAndFilled(t *testing.T) {
	r := newStyleRegistry(t)
	if err := r.SetEnabled("style", true); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveCustomStyle("# 插件风格\n"); err != nil {
		t.Fatal(err)
	}
	got, err := r.StyleState()
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != StyleSourcePlugin {
		t.Fatalf("插件启用且非空应生效，实际 %q", got.Source)
	}
	if got.Content != "# 插件风格\n" {
		t.Fatalf("应带回插件风格正文，实际 %q", got.Content)
	}
}

func TestStyleFallsBackWhenPluginDisabled(t *testing.T) {
	r := newStyleRegistry(t)
	if err := r.SaveCustomStyle("# 插件风格\n"); err != nil {
		t.Fatal(err)
	}
	// 只存不启用：风格不该生效，但文件要留着。
	got, err := r.StyleState()
	if err != nil {
		t.Fatal(err)
	}
	if got.Source == StyleSourcePlugin {
		t.Fatal("插件没启用时不该用插件风格")
	}
	if _, err := os.Stat(r.store.CustomStylePath()); err != nil {
		t.Fatalf("关闭插件不应删除插件风格文件: %v", err)
	}
}

func TestResolveStyleContentMatchesState(t *testing.T) {
	r := newStyleRegistry(t)
	if err := r.SetEnabled("style", true); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveCustomStyle("# 插件风格\n"); err != nil {
		t.Fatal(err)
	}
	content, err := r.ResolveStyleContent()
	if err != nil {
		t.Fatal(err)
	}
	if content != "# 插件风格\n" {
		t.Fatalf("生成时应拿到插件风格正文，实际 %q", content)
	}
}
