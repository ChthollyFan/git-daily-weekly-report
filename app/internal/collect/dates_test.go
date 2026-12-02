package collect

import (
	"testing"
	"time"
)

func mustDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		t.Fatalf("解析日期失败: %v", err)
	}
	return d
}

func TestResolveRangeDaily(t *testing.T) {
	got := ResolveRange(KindDaily, mustDay(t, "2026-12-02"), 7)
	if got.Start.Format("2006-01-02") != "2026-12-02" || got.End.Format("2006-01-02") != "2026-12-02" {
		t.Fatalf("日报区间错误: %v", got)
	}
}

func TestResolveRangeWeeklyMidWeek(t *testing.T) {
	got := ResolveRange(KindWeekly, mustDay(t, "2026-12-02"), 7)
	if got.Start.Format("2006-01-02") != "2026-11-30" || got.End.Format("2006-01-02") != "2026-12-02" {
		t.Fatalf("周三的周报区间应是本周一至今天，实际: %v", got)
	}
}

func TestResolveRangeWeeklyOnMonday(t *testing.T) {
	got := ResolveRange(KindWeekly, mustDay(t, "2026-11-30"), 7)
	if got.Start.Format("2006-01-02") != "2026-11-30" {
		t.Fatalf("周一当天区间应只剩一天，实际: %v", got)
	}
}

func TestResolveRangeWeeklyAcrossYear(t *testing.T) {
	got := ResolveRange(KindWeekly, mustDay(t, "2026-01-01"), 7)
	if got.Start.Format("2006-01-02") != "2025-12-29" {
		t.Fatalf("跨年周报应从 2025-12-29 起，实际: %v", got)
	}
}

func TestResolveRangeWeeklyTruncatedByDays(t *testing.T) {
	got := ResolveRange(KindWeekly, mustDay(t, "2026-12-02"), 2)
	if got.Start.Format("2006-01-02") != "2026-12-01" {
		t.Fatalf("days=2 时应截到前一天，实际: %v", got)
	}
}

func TestParseKind(t *testing.T) {
	if _, err := ParseKind("monthly"); err == nil {
		t.Fatal("未知类型必须报错")
	}
	if k, err := ParseKind("weekly"); err != nil || k != KindWeekly {
		t.Fatalf("weekly 解析失败: %v %v", k, err)
	}
}
