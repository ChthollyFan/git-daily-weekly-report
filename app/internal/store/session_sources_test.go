package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSessionSourcesEmptyWhenMissing(t *testing.T) {
	s := newStore(t)
	state, err := s.SessionSources()
	if err != nil {
		t.Fatalf("没有文件时不该报错: %v", err)
	}
	if state.Version != sessionSourcesVersion {
		t.Fatalf("缺省版本号应为 1，实际 %d", state.Version)
	}
	if len(state.Sources) != 0 {
		t.Fatalf("默认应为空映射，实际 %v", state.Sources)
	}
	if _, err := os.Stat(filepath.Join(s.Root(), "session_sources.json")); !os.IsNotExist(err) {
		t.Fatal("只读查询不应创建文件")
	}
}

func TestSetSessionSourceEnabledRoundTrip(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	if err := s.SetSessionSourceEnabled("dsh", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSessionSourceEnabled("dsh", false); err != nil {
		t.Fatal(err)
	}
	// 换一个实例读同一目录，模拟重启
	state, err := New(root).SessionSources()
	if err != nil {
		t.Fatal(err)
	}
	if state.Version != sessionSourcesVersion {
		t.Fatalf("版本号应为 1，实际 %d", state.Version)
	}
	if enabled, ok := state.Sources["dsh"]; !ok || enabled {
		t.Fatalf("最后一次关闭应持久化，实际 %v", state.Sources)
	}
}

func TestSetSessionSourceEnabledOverwritesCorruptFile(t *testing.T) {
	s := newStore(t)
	if err := os.WriteFile(filepath.Join(s.Root(), "session_sources.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionSources(); err == nil {
		t.Fatal("损坏文件应返回错误")
	}
	if err := s.SetSessionSourceEnabled("dsh", false); err != nil {
		t.Fatal(err)
	}
	state, err := s.SessionSources()
	if err != nil {
		t.Fatalf("写入后应恢复为合法文件: %v", err)
	}
	if enabled, ok := state.Sources["dsh"]; !ok || enabled {
		t.Fatalf("覆写后应记录关闭，实际 %v", state.Sources)
	}
}
