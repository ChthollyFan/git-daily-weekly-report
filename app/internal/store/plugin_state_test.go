package store

import "testing"

func TestPluginsEmptyWhenMissing(t *testing.T) {
	state, err := newStore(t).Plugins()
	if err != nil {
		t.Fatalf("没有文件时不该报错: %v", err)
	}
	if len(state.Enabled) != 0 {
		t.Fatalf("默认应全部关闭，实际 %v", state.Enabled)
	}
	if state.Version != 1 {
		t.Fatalf("缺省版本号应为 1，实际 %d", state.Version)
	}
}

func TestSetPluginEnabledRoundTrip(t *testing.T) {
	s := newStore(t)
	for _, id := range []string{"style", "schedule"} {
		if err := s.SetPluginEnabled(id, true); err != nil {
			t.Fatalf("启用 %s 失败: %v", id, err)
		}
	}
	state, err := s.Plugins()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Enabled) != 2 {
		t.Fatalf("应记录两个启用项，实际 %v", state.Enabled)
	}
}

func TestSetPluginEnabledIsIdempotent(t *testing.T) {
	s := newStore(t)
	for i := 0; i < 3; i++ {
		if err := s.SetPluginEnabled("style", true); err != nil {
			t.Fatal(err)
		}
	}
	state, _ := s.Plugins()
	if len(state.Enabled) != 1 {
		t.Fatalf("重复启用不该重复记录，实际 %v", state.Enabled)
	}
}

func TestSetPluginDisabledRemovesEntry(t *testing.T) {
	s := newStore(t)
	if err := s.SetPluginEnabled("style", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPluginEnabled("style", false); err != nil {
		t.Fatal(err)
	}
	state, _ := s.Plugins()
	if len(state.Enabled) != 0 {
		t.Fatalf("关闭后应移除，实际 %v", state.Enabled)
	}
}

// 关闭不存在的项不该报错，也不该凭空写入一行。
func TestDisableUnknownPluginIsNoop(t *testing.T) {
	s := newStore(t)
	if err := s.SetPluginEnabled("nope", false); err != nil {
		t.Fatalf("关闭未知插件应静默成功: %v", err)
	}
	state, _ := s.Plugins()
	if len(state.Enabled) != 0 {
		t.Fatalf("不该出现未知项，实际 %v", state.Enabled)
	}
}

// store 层不判断 id 合法性，只负责原样存取；过滤交给 plugin 包。
func TestPluginsPreservesUnknownID(t *testing.T) {
	s := newStore(t)
	if err := s.SetPluginEnabled("ghost", true); err != nil {
		t.Fatal(err)
	}
	state, _ := s.Plugins()
	if len(state.Enabled) != 1 || state.Enabled[0] != "ghost" {
		t.Fatalf("store 层应原样保存，实际 %v", state.Enabled)
	}
}
