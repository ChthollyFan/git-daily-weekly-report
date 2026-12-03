package store

import (
	"fmt"
	"testing"
)

// newPushStore 建一个空数据目录，供推送记录测试复用。
func newPushStore(t *testing.T) *Store {
	t.Helper()
	return New(t.TempDir())
}

// TestPushHistoryEmpty 验证新数据目录下读出来的是空状态而不是错误。
func TestPushHistoryEmpty(t *testing.T) {
	st := newPushStore(t)
	file, err := st.PushHistory()
	if err != nil {
		t.Fatalf("读取空的推送记录失败: %v", err)
	}
	if file.Version != pushHistoryVersion {
		t.Fatalf("版本号应为 %d，实际 %d", pushHistoryVersion, file.Version)
	}
	if len(file.Records) != 0 {
		t.Fatalf("新数据目录不该有推送记录，实际 %d 条", len(file.Records))
	}
}

// TestAppendPushRecord 验证追加一条记录后能按计划号查回来。
func TestAppendPushRecord(t *testing.T) {
	st := newPushStore(t)
	rec := PushRecord{
		At:         "2026-12-03T21:00:00",
		PlanID:     "pl_test01",
		ReportDate: "2026-12-03",
		ReportPath: `C:\reports\a\2026-12-03-daily.md`,
		Result:     PushResultOK,
		Channel:    "windows-toast",
	}
	if err := st.AppendPushRecord(rec); err != nil {
		t.Fatalf("追加推送记录失败: %v", err)
	}
	file, err := st.PushHistory()
	if err != nil {
		t.Fatalf("读取推送记录失败: %v", err)
	}
	if len(file.Records) != 1 {
		t.Fatalf("应有 1 条推送记录，实际 %d 条", len(file.Records))
	}
	if file.Records[0].ReportPath != rec.ReportPath {
		t.Fatalf("报告路径应为 %q，实际 %q", rec.ReportPath, file.Records[0].ReportPath)
	}
}

// TestAppendPushRecordTrimsPerPlan 验证同一个计划只保留最近 20 条。
func TestAppendPushRecordTrimsPerPlan(t *testing.T) {
	st := newPushStore(t)
	for i := 0; i < 25; i++ {
		rec := PushRecord{
			At:      fmt.Sprintf("2026-12-03T21:%02d:00", i),
			PlanID:  "pl_trim",
			Result:  PushResultOK,
			Channel: "windows-toast",
		}
		if err := st.AppendPushRecord(rec); err != nil {
			t.Fatalf("追加第 %d 条推送记录失败: %v", i, err)
		}
	}
	file, err := st.PushHistory()
	if err != nil {
		t.Fatalf("读取推送记录失败: %v", err)
	}
	if len(file.Records) != pushHistoryPerPlan {
		t.Fatalf("应只保留 %d 条，实际 %d 条", pushHistoryPerPlan, len(file.Records))
	}
	// 保留的应该是最新的那批，最后一条是第 24 次追加的时间。
	last := file.Records[len(file.Records)-1]
	if last.At != "2026-12-03T21:24:00" {
		t.Fatalf("最后一条应为最新的记录，实际 %q", last.At)
	}
}

// TestAppendPushRecordSeparatesPlans 验证不同计划各自独立计数，互不裁剪。
func TestAppendPushRecordSeparatesPlans(t *testing.T) {
	st := newPushStore(t)
	for i := 0; i < pushHistoryPerPlan+3; i++ {
		if err := st.AppendPushRecord(PushRecord{PlanID: "pl_a", At: "2026-12-03T21:00:00", Result: PushResultOK}); err != nil {
			t.Fatalf("追加 pl_a 失败: %v", err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := st.AppendPushRecord(PushRecord{PlanID: "pl_b", At: "2026-12-03T21:00:00", Result: PushResultFailed, Reason: "通知被系统拦截"}); err != nil {
			t.Fatalf("追加 pl_b 失败: %v", err)
		}
	}
	file, err := st.PushHistory()
	if err != nil {
		t.Fatalf("读取推送记录失败: %v", err)
	}
	if len(file.Records) != pushHistoryPerPlan+2 {
		t.Fatalf("应为 %d 条，实际 %d 条", pushHistoryPerPlan+2, len(file.Records))
	}
	var countB int
	for _, r := range file.Records {
		if r.PlanID == "pl_b" {
			countB++
		}
	}
	if countB != 2 {
		t.Fatalf("pl_b 应有 2 条记录，实际 %d 条", countB)
	}
}
