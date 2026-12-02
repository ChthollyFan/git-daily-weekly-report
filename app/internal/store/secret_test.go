//go:build windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveAndLoadAPIKey(t *testing.T) {
	s := newStore(t)
	if err := s.SaveAPIKey("sk-test-1234567890"); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	got, err := s.LoadAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if got != "sk-test-1234567890" {
		t.Fatalf("回读不一致: %q", got)
	}
}

func TestSavedKeyIsNotPlaintext(t *testing.T) {
	s := newStore(t)
	const plain = "sk-very-secret-value"
	if err := s.SaveAPIKey(plain); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(s.Root(), "secrets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), plain) {
		t.Fatal("明文密钥被直接写进了磁盘")
	}
}

func TestLoadAPIKeyMissing(t *testing.T) {
	if _, err := newStore(t).LoadAPIKey(); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("没存过密钥应返回 ErrNoAPIKey，实际 %v", err)
	}
}
