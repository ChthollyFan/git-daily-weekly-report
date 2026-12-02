package store

import (
	"os"
	"strings"
	"testing"
)

func TestEnsureStyleWritesDefaultOnce(t *testing.T) {
	s := New(t.TempDir())
	path, err := s.EnsureStyle("# 默认风格\n规则一\n")
	if err != nil {
		t.Fatalf("EnsureStyle: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取风格文件: %v", err)
	}
	if !strings.Contains(string(data), "规则一") {
		t.Fatalf("首次写入内容不对: %q", string(data))
	}

	// 用户改过之后不能被默认内容覆盖
	if err := os.WriteFile(path, []byte("用户改过的风格\n"), 0o644); err != nil {
		t.Fatalf("改写风格文件: %v", err)
	}
	if _, err := s.EnsureStyle("# 默认风格\n规则一\n"); err != nil {
		t.Fatalf("第二次 EnsureStyle: %v", err)
	}
	again, _ := os.ReadFile(path)
	if string(again) != "用户改过的风格\n" {
		t.Fatalf("已有内容被覆盖了: %q", string(again))
	}
}

func TestReadStyleFallsBackWhenMissing(t *testing.T) {
	s := New(t.TempDir())
	got, err := s.ReadStyle("默认内容")
	if err != nil {
		t.Fatalf("ReadStyle: %v", err)
	}
	if !strings.Contains(got, "默认内容") {
		t.Fatalf("缺失时应回落到默认内容，got %q", got)
	}

	// 文件被删掉后应重新写回默认
	if err := os.Remove(s.StylePath()); err != nil {
		t.Fatalf("删除风格文件: %v", err)
	}
	if _, err := s.ReadStyle("默认内容"); err != nil {
		t.Fatalf("删除后 ReadStyle: %v", err)
	}
	if _, err := os.Stat(s.StylePath()); err != nil {
		t.Fatalf("删除后应重新写出默认文件: %v", err)
	}
}
