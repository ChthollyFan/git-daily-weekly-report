package plugin

import (
	"testing"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

func newRegistry(t *testing.T) *Registry {
	t.Helper()
	return New(store.New(t.TempDir()))
}

func TestAllHasThreeBuiltins(t *testing.T) {
	all := newRegistry(t).All()
	if len(all) != 3 {
		t.Fatalf("内置插件应为三个，实际 %d", len(all))
	}
	ids := map[string]bool{}
	for _, d := range all {
		ids[d.ID] = true
		if d.Name == "" || d.Summary == "" {
			t.Fatalf("插件 %q 缺名称或简介", d.ID)
		}
	}
	for _, want := range []string{"style", "schedule", AgentSessionsID} {
		if !ids[want] {
			t.Fatalf("缺少插件 %q，实际 %v", want, ids)
		}
	}
}

func TestDisabledByDefault(t *testing.T) {
	r := newRegistry(t)
	for _, d := range r.All() {
		if r.IsEnabled(d.ID) {
			t.Fatalf("%s 默认应为关闭", d.ID)
		}
	}
}

func TestSetEnabledPersists(t *testing.T) {
	dir := t.TempDir()
	r := New(store.New(dir))
	if err := r.SetEnabled("style", true); err != nil {
		t.Fatal(err)
	}
	// 换一个实例读同一目录，模拟重启
	if !New(store.New(dir)).IsEnabled("style") {
		t.Fatal("启用状态应落盘，重启后仍生效")
	}
}

func TestSetEnabledUnknownIDRejected(t *testing.T) {
	if err := newRegistry(t).SetEnabled("ghost", true); err == nil {
		t.Fatal("未知插件应拒绝启用")
	}
}

func TestUnknownIDNotEnabled(t *testing.T) {
	r := newRegistry(t)
	if err := r.store.SetPluginEnabled("ghost", true); err != nil {
		t.Fatal(err)
	}
	if r.IsEnabled("ghost") {
		t.Fatal("不在注册表里的 id 不该被认作已启用")
	}
}
