package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/session"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

// TestScheduleSessionWarningReasonTruncates 验证计划任务执行记录里的会话警告被压成一行并按字符截断。
func TestScheduleSessionWarningReasonTruncates(t *testing.T) {
	if got := scheduleSessionWarningReason(nil); got != "" {
		t.Fatalf("无警告时应返回空串，实际 %q", got)
	}
	if got := scheduleSessionWarningReason([]string{"a", "b"}); got != "会话读取警告：a；b" {
		t.Fatalf("警告拼接不对，实际 %q", got)
	}
	long := strings.Repeat("警告内容", 100)
	got := scheduleSessionWarningReason([]string{long})
	if !strings.HasSuffix(got, "…") || utf8.RuneCountInString(got) > scheduleWarningReasonLimit+1 {
		t.Fatalf("超长警告应截断并加省略号，实际长度 %d", utf8.RuneCountInString(got))
	}
}

// TestListAndSetSessionSources 验证来源列表带可用性、默认开启与开关持久化。
func TestListAndSetSessionSources(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DSH_HOME", home)
	a := &App{
		st:             store.New(filepath.Join(t.TempDir(), "app")),
		sessionSources: session.DefaultRegistry(),
	}
	list := a.ListSessionSources()
	if len(list) != 1 || list[0].ID != "dsh" {
		t.Fatalf("应只列出 dsh 来源，实际 %+v", list)
	}
	if !list[0].Enabled {
		t.Fatal("未保存开关时应按来源默认值开启")
	}
	if !list[0].Available || list[0].Path != filepath.Join(home, "sessions") {
		t.Fatalf("可用性与路径不对，实际 %+v", list[0])
	}
	if err := a.SetSessionSourceEnabled("dsh", false); err != nil {
		t.Fatal(err)
	}
	if a.ListSessionSources()[0].Enabled {
		t.Fatal("关闭后列表应显示未开启")
	}
	if err := a.SetSessionSourceEnabled("ghost", true); err == nil {
		t.Fatal("未知来源应拒绝设置")
	}
}
