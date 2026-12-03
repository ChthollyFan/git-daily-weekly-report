package schedule

import (
	"testing"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

// 固定参考时间：2026-12-03 是星期四。
func refTime() time.Time {
	return time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
}

// TestSlotAtDaily 日报取 <= now 的最近一个计划时刻。
func TestSlotAtDaily(t *testing.T) {
	now := refTime()

	notYet := store.Schedule{Kind: store.ScheduleKindDaily, Hour: 18, Minute: 30}
	if got, want := slotAt(notYet, now), time.Date(2026, 12, 2, 18, 30, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("未到点应取昨天: got %v want %v", got, want)
	}

	passed := store.Schedule{Kind: store.ScheduleKindDaily, Hour: 9, Minute: 0}
	if got, want := slotAt(passed, now), time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("已过点应取今天: got %v want %v", got, want)
	}

	exact := store.Schedule{Kind: store.ScheduleKindDaily, Hour: 12, Minute: 0}
	if got, want := slotAt(exact, now), time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("正好到点应取今天: got %v want %v", got, want)
	}
}

// TestSlotAtWeekly 周报取 <= now 的最近一个该星期的时刻。
func TestSlotAtWeekly(t *testing.T) {
	now := refTime() // 星期四

	// 星期五还没到，取上周五。
	friday := store.Schedule{Kind: store.ScheduleKindWeekly, Hour: 10, Minute: 0, Weekdays: []int{5}}
	if got, want := slotAt(friday, now), time.Date(2026, 11, 27, 10, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("周五未到应取上周五: got %v want %v", got, want)
	}

	// 星期四 9:00 已过，取今天。
	thursday := store.Schedule{Kind: store.ScheduleKindWeekly, Hour: 9, Minute: 0, Weekdays: []int{4}}
	if got, want := slotAt(thursday, now), time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("周四已过应取今天: got %v want %v", got, want)
	}

	// 星期四 18:00 还没到，取上周四。
	thursdayLate := store.Schedule{Kind: store.ScheduleKindWeekly, Hour: 18, Minute: 0, Weekdays: []int{4}}
	if got, want := slotAt(thursdayLate, now), time.Date(2026, 11, 26, 18, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("周四未到应取上周四: got %v want %v", got, want)
	}

	// 星期日用 7 表示，跨周计算不能错。
	sunday := store.Schedule{Kind: store.ScheduleKindWeekly, Hour: 20, Minute: 0, Weekdays: []int{7}}
	if got, want := slotAt(sunday, now), time.Date(2026, 11, 29, 20, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("周日应取上周日: got %v want %v", got, want)
	}
}

// TestSlotAtCrossMonth 跨月边界。
func TestSlotAtCrossMonth(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 30, 0, 0, time.Local)
	plan := store.Schedule{Kind: store.ScheduleKindDaily, Hour: 23, Minute: 0}
	if got, want := slotAt(plan, now), time.Date(2025, 12, 31, 23, 0, 0, 0, time.Local); !got.Equal(want) {
		t.Fatalf("跨月应取去年最后一天: got %v want %v", got, want)
	}
}

// newScheduler 建一个带一张卡片与一条计划的调度器，回调只记录触发。
func newScheduler(t *testing.T, plan store.Schedule) (*Scheduler, *[]time.Time) {
	t.Helper()
	st := store.New(t.TempDir())
	card, _, err := st.AddCard(t.TempDir())
	if err != nil {
		t.Fatalf("建卡片失败: %v", err)
	}
	plan.CardID = card.ID
	saved, err := st.SaveSchedule(plan)
	if err != nil {
		t.Fatalf("建计划失败: %v", err)
	}
	_ = saved

	var fired []time.Time
	s := New(st, func(p store.Schedule, day time.Time) { fired = append(fired, day) })
	return s, &fired
}

// TestTickFiresOnce 命中窗口内只触发一次。
func TestTickFiresOnce(t *testing.T) {
	s, fired := newScheduler(t, store.Schedule{Kind: store.ScheduleKindDaily, Hour: 12, Minute: 0, Enabled: true})

	slot := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	s.Tick(slot.Add(10 * time.Second))
	s.Tick(slot.Add(40 * time.Second))

	if len(*fired) != 1 {
		t.Fatalf("触发次数 = %d, 期望 1", len(*fired))
	}
	if !(*fired)[0].Equal(slot) {
		t.Fatalf("触发日期 = %v, 期望 %v", (*fired)[0], slot)
	}
}

// TestTickSkipsOutOfWindow 超过容忍窗口（应用当时不在）不补跑。
func TestTickSkipsOutOfWindow(t *testing.T) {
	s, fired := newScheduler(t, store.Schedule{Kind: store.ScheduleKindDaily, Hour: 12, Minute: 0, Enabled: true})

	slot := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	s.Tick(slot.Add(5 * time.Minute))

	if len(*fired) != 0 {
		t.Fatalf("超出窗口不应触发，实际 %d 次", len(*fired))
	}
}

// TestTickSkipsDisabled 计划关掉就不触发。
func TestTickSkipsDisabled(t *testing.T) {
	s, fired := newScheduler(t, store.Schedule{Kind: store.ScheduleKindDaily, Hour: 12, Minute: 0, Enabled: false})

	slot := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	s.Tick(slot.Add(10 * time.Second))

	if len(*fired) != 0 {
		t.Fatalf("关掉的计划不应触发，实际 %d 次", len(*fired))
	}
}

// TestTickRespectsPluginOff 插件关闭时整轮不触发。
func TestTickRespectsPluginOff(t *testing.T) {
	s, fired := newScheduler(t, store.Schedule{Kind: store.ScheduleKindDaily, Hour: 12, Minute: 0, Enabled: true})
	s.SetPluginEnabled(func() bool { return false })

	slot := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	s.Tick(slot.Add(10 * time.Second))

	if len(*fired) != 0 {
		t.Fatalf("插件关闭时不应触发，实际 %d 次", len(*fired))
	}
}

// TestReportMissedLogsOnce 启动时错过只写日志，不补跑。
func TestReportMissedLogsOnce(t *testing.T) {
	s, fired := newScheduler(t, store.Schedule{Kind: store.ScheduleKindDaily, Hour: 12, Minute: 0, Enabled: true})

	var logs []string
	s.SetLogf(func(line string) { logs = append(logs, line) })

	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.Local)
	s.ReportMissed(now)
	s.ReportMissed(now)

	if len(*fired) != 0 {
		t.Fatalf("错过不应补跑，实际 %d 次", len(*fired))
	}
	if len(logs) != 1 {
		t.Fatalf("错过日志条数 = %d, 期望 1: %v", len(logs), logs)
	}
}
