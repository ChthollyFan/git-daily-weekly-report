package store

import (
	"testing"
	"time"
)

// newScheduleStore 建一个带一张卡片的临时仓库，供计划相关测试使用。
func newScheduleStore(t *testing.T) (*Store, Card) {
	t.Helper()
	st := newStore(t)
	repo := t.TempDir()
	card, _, err := st.AddCard(repo)
	if err != nil {
		t.Fatalf("建卡片失败: %v", err)
	}
	return st, card
}

// TestSchedulesEmptyDefault 没有 schedules.json 时返回空列表且版本为 1，不报错。
func TestSchedulesEmptyDefault(t *testing.T) {
	st, _ := newScheduleStore(t)

	file, err := st.Schedules()
	if err != nil {
		t.Fatalf("读空计划失败: %v", err)
	}
	if file.Version != 1 {
		t.Fatalf("版本 = %d, 期望 1", file.Version)
	}
	if len(file.Plans) != 0 {
		t.Fatalf("计划数 = %d, 期望 0", len(file.Plans))
	}
}

// TestSaveScheduleAssignsID 新建计划要分配 id 与创建时间。
func TestSaveScheduleAssignsID(t *testing.T) {
	st, card := newScheduleStore(t)

	saved, err := st.SaveSchedule(Schedule{
		CardID: card.ID, Kind: "daily", Hour: 18, Minute: 30, Enabled: true, Notify: true,
	})
	if err != nil {
		t.Fatalf("保存计划失败: %v", err)
	}
	if saved.ID == "" {
		t.Fatal("新建计划没有分配 id")
	}
	if saved.CreatedAt == "" {
		t.Fatal("新建计划没有创建时间")
	}

	file, err := st.Schedules()
	if err != nil {
		t.Fatalf("回读计划失败: %v", err)
	}
	if len(file.Plans) != 1 || file.Plans[0].ID != saved.ID {
		t.Fatalf("回读计划不符: %+v", file.Plans)
	}
}

// TestSaveScheduleUpdateKeepsCreatedAt 改已有计划时保留 id 与创建时间。
func TestSaveScheduleUpdateKeepsCreatedAt(t *testing.T) {
	st, card := newScheduleStore(t)

	first, err := st.SaveSchedule(Schedule{CardID: card.ID, Kind: "daily", Hour: 9, Minute: 0, Enabled: true})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	first.Hour = 10
	second, err := st.SaveSchedule(first)
	if err != nil {
		t.Fatalf("更新计划失败: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("id 变了: %s -> %s", first.ID, second.ID)
	}
	if second.CreatedAt != first.CreatedAt {
		t.Fatalf("创建时间变了: %s -> %s", first.CreatedAt, second.CreatedAt)
	}

	file, _ := st.Schedules()
	if len(file.Plans) != 1 {
		t.Fatalf("更新后计划数 = %d, 期望 1", len(file.Plans))
	}
	if file.Plans[0].Hour != 10 {
		t.Fatalf("小时 = %d, 期望 10", file.Plans[0].Hour)
	}
}

// TestDeleteSchedule 删除后列表里不再出现。
func TestDeleteSchedule(t *testing.T) {
	st, card := newScheduleStore(t)
	saved, err := st.SaveSchedule(Schedule{CardID: card.ID, Kind: "daily", Hour: 9, Enabled: true})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	if err := st.DeleteSchedule(saved.ID); err != nil {
		t.Fatalf("删除计划失败: %v", err)
	}
	file, _ := st.Schedules()
	if len(file.Plans) != 0 {
		t.Fatalf("删除后计划数 = %d, 期望 0", len(file.Plans))
	}
	if err := st.DeleteSchedule("pl_nope"); err == nil {
		t.Fatal("删除不存在的计划应当报错")
	}
}

// TestSetScheduleEnabledAndNotify 两个开关各自独立持久化。
func TestSetScheduleEnabledAndNotify(t *testing.T) {
	st, card := newScheduleStore(t)
	saved, err := st.SaveSchedule(Schedule{CardID: card.ID, Kind: "daily", Hour: 9, Enabled: true, Notify: true})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	if err := st.SetScheduleEnabled(saved.ID, false); err != nil {
		t.Fatalf("关计划失败: %v", err)
	}
	if err := st.SetScheduleNotify(saved.ID, false); err != nil {
		t.Fatalf("关通知失败: %v", err)
	}

	file, _ := st.Schedules()
	got := file.Plans[0]
	if got.Enabled || got.Notify {
		t.Fatalf("开关未生效: enabled=%v notify=%v", got.Enabled, got.Notify)
	}
}

// TestRecordScheduleRun 记录一次执行结果，并覆盖上一次。
func TestRecordScheduleRun(t *testing.T) {
	st, card := newScheduleStore(t)
	saved, err := st.SaveSchedule(Schedule{CardID: card.ID, Kind: "daily", Hour: 9, Enabled: true})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	run := ScheduleRun{ScheduledFor: "2026-12-03T09:00:00", Result: "ok", ReportPath: "daily/2026-12-03.md"}
	if err := st.RecordScheduleRun(saved.ID, run); err != nil {
		t.Fatalf("记录执行结果失败: %v", err)
	}

	file, _ := st.Schedules()
	if file.Plans[0].LastRun == nil || file.Plans[0].LastRun.Result != "ok" {
		t.Fatalf("执行结果未写入: %+v", file.Plans[0].LastRun)
	}

	run.Result = "failed"
	run.Reason = "模型超时"
	if err := st.RecordScheduleRun(saved.ID, run); err != nil {
		t.Fatalf("覆盖执行结果失败: %v", err)
	}
	file, _ = st.Schedules()
	if file.Plans[0].LastRun.Result != "failed" || file.Plans[0].LastRun.Reason != "模型超时" {
		t.Fatalf("执行结果未覆盖: %+v", file.Plans[0].LastRun)
	}
}

// TestValidateSchedule 校验卡片存在、类型与时间范围。
func TestValidateSchedule(t *testing.T) {
	st, card := newScheduleStore(t)

	cases := []struct {
		name string
		in   Schedule
		ok   bool
	}{
		{"正常日报", Schedule{CardID: card.ID, Kind: "daily", Hour: 9, Minute: 0}, true},
		{"正常周报", Schedule{CardID: card.ID, Kind: "weekly", Hour: 9, Minute: 0, Weekdays: []int{5}}, true},
		{"卡片不存在", Schedule{CardID: "card_x", Kind: "daily", Hour: 9}, false},
		{"类型非法", Schedule{CardID: card.ID, Kind: "monthly", Hour: 9}, false},
		{"小时越界", Schedule{CardID: card.ID, Kind: "daily", Hour: 24}, false},
		{"分钟越界", Schedule{CardID: card.ID, Kind: "daily", Hour: 9, Minute: 60}, false},
		{"周报缺星期", Schedule{CardID: card.ID, Kind: "weekly", Hour: 9}, false},
	}
	for _, c := range cases {
		err := st.ValidateSchedule(c.in)
		if c.ok && err != nil {
			t.Fatalf("%s: 期望通过，实际 %v", c.name, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("%s: 期望报错，实际通过", c.name)
		}
	}
}

// TestMarkSchedulesSeen 记录应用最后一次在线时间。
func TestMarkSchedulesSeen(t *testing.T) {
	st, _ := newScheduleStore(t)
	at := time.Date(2026, 12, 3, 15, 0, 0, 0, time.Local)

	if err := st.MarkSchedulesSeen(at); err != nil {
		t.Fatalf("记录在线时间失败: %v", err)
	}

	file, err := st.Schedules()
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if file.AppLastSeenAt != "2026-12-03T15:00:00" {
		t.Fatalf("在线时间 = %q, 期望 2026-12-03T15:00:00", file.AppLastSeenAt)
	}
}

// TestSaveScheduleRejectsUnknownCard 保存前卡不存在要报错，不落盘。
func TestSaveScheduleRejectsUnknownCard(t *testing.T) {
	st, _ := newScheduleStore(t)

	_, err := st.SaveSchedule(Schedule{CardID: "card_nope", Kind: "daily", Hour: 9})
	if err == nil {
		t.Fatal("卡片不存在时保存应当报错")
	}

	file, _ := st.Schedules()
	if len(file.Plans) != 0 {
		t.Fatalf("非法计划不应落盘，实际 %d 条", len(file.Plans))
	}
}
