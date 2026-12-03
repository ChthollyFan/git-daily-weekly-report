package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	schedulesFileName = "schedules.json"
	schedulesVersion  = 1

	// ScheduleTimeLayout 是计划时间字段的序列化格式（本地时间，秒截断）。
	ScheduleTimeLayout = "2006-01-02T15:04:05"

	// ScheduleKindDaily / ScheduleKindWeekly 是唯一允许的两种计划类型。
	ScheduleKindDaily  = "daily"
	ScheduleKindWeekly = "weekly"
)

// ScheduleRun 是一次计划执行的结果快照，只保留最近一次。
type ScheduleRun struct {
	ScheduledFor string `json:"scheduledFor"`
	StartedAt    string `json:"startedAt"`
	FinishedAt   string `json:"finishedAt"`
	Result       string `json:"result"`
	Reason       string `json:"reason"`
	ReportPath   string `json:"reportPath"`
}

// Schedule 是一条生成计划：某张卡片、哪种报告、一周里哪几天、几点跑。
// Weekdays 是 ISO 星期（周一为 1，周日为 7）的多选集合，日报和周报都用它。
type Schedule struct {
	ID        string       `json:"id"`
	CardID    string       `json:"cardId"`
	Kind      string       `json:"kind"`
	Hour      int          `json:"hour"`
	Minute    int          `json:"minute"`
	Weekdays  []int        `json:"weekdays"`
	Enabled   bool         `json:"enabled"`
	Notify    bool         `json:"notify"`
	LastRun   *ScheduleRun `json:"lastRun,omitempty"`
	CreatedAt string       `json:"createdAt"`
	UpdatedAt string       `json:"updatedAt"`
}

// SchedulesFile 是 schedules.json 的整体结构。
type SchedulesFile struct {
	Version       int        `json:"version"`
	AppLastSeenAt string     `json:"appLastSeenAt"`
	Plans         []Schedule `json:"plans"`
}

// schedulesPath 返回计划文件的路径。
func (s *Store) schedulesPath() string { return filepath.Join(s.root, schedulesFileName) }

// Schedules 读取全部计划；文件不存在时返回空结构。
func (s *Store) Schedules() (SchedulesFile, error) {
	var file SchedulesFile
	err := readJSON(s.schedulesPath(), &file)
	if err != nil && !os.IsNotExist(err) {
		return emptySchedules(), err
	}
	if file.Version == 0 {
		file.Version = schedulesVersion
	}
	if file.Plans == nil {
		file.Plans = []Schedule{}
	}
	return file, nil
}

// emptySchedules 返回一份干净的计划文件。
func emptySchedules() SchedulesFile {
	return SchedulesFile{Version: schedulesVersion, Plans: []Schedule{}}
}

// ValidateSchedule 校验计划字段；卡片必须存在，时间必须落在合法区间。
func (s *Store) ValidateSchedule(plan Schedule) error {
	if _, ok := s.Card(plan.CardID); !ok {
		return fmt.Errorf("卡片不存在: %s", plan.CardID)
	}
	if plan.Kind != ScheduleKindDaily && plan.Kind != ScheduleKindWeekly {
		return fmt.Errorf("报告类型不合法: %s", plan.Kind)
	}
	if plan.Hour < 0 || plan.Hour > 23 {
		return fmt.Errorf("小时越界: %d", plan.Hour)
	}
	if plan.Minute < 0 || plan.Minute > 59 {
		return fmt.Errorf("分钟越界: %d", plan.Minute)
	}
	// 日报的 Weekdays 可以留空，表示每天都跑；周报必须勾至少一天。
	if plan.Kind == ScheduleKindWeekly && len(plan.Weekdays) == 0 {
		return errors.New("周报至少要选一个星期几")
	}
	seen := make(map[int]bool, len(plan.Weekdays))
	for _, day := range plan.Weekdays {
		if day < 1 || day > 7 {
			return fmt.Errorf("星期几越界（应为 1-7）: %d", day)
		}
		if seen[day] {
			return fmt.Errorf("星期几重复: %d", day)
		}
		seen[day] = true
	}
	return nil
}

// SaveSchedule 新建或更新一条计划；新建时分配 id 与创建时间，更新时保留创建时间。
func (s *Store) SaveSchedule(plan Schedule) (Schedule, error) {
	if err := s.ValidateSchedule(plan); err != nil {
		return Schedule{}, err
	}

	file, err := s.Schedules()
	if err != nil {
		return Schedule{}, err
	}

	now := time.Now().Format(ScheduleTimeLayout)
	plan.UpdatedAt = now
	if plan.ID == "" {
		plan.ID = newPlanID()
		plan.CreatedAt = now
		file.Plans = append(file.Plans, plan)
	} else {
		idx := indexOfPlan(file.Plans, plan.ID)
		if idx < 0 {
			return Schedule{}, fmt.Errorf("计划不存在: %s", plan.ID)
		}
		// 创建时间与上次执行结果都以磁盘上的为准：前者前端回传时会丢，
		// 后者只由调度器写入，编辑计划设置不应把它抹掉。
		plan.CreatedAt = file.Plans[idx].CreatedAt
		plan.LastRun = file.Plans[idx].LastRun
		file.Plans[idx] = plan
	}

	if err := writeJSON(s.schedulesPath(), file); err != nil {
		return Schedule{}, err
	}
	return plan, nil
}

// DeleteSchedule 删除一条计划。
func (s *Store) DeleteSchedule(id string) error {
	file, err := s.Schedules()
	if err != nil {
		return err
	}
	idx := indexOfPlan(file.Plans, id)
	if idx < 0 {
		return fmt.Errorf("计划不存在: %s", id)
	}
	file.Plans = append(file.Plans[:idx], file.Plans[idx+1:]...)
	return writeJSON(s.schedulesPath(), file)
}

// SetScheduleEnabled 开关一条计划，不清空它的其他设置。
func (s *Store) SetScheduleEnabled(id string, enabled bool) error {
	return s.updateSchedule(id, func(plan *Schedule) { plan.Enabled = enabled })
}

// SetScheduleNotify 开关一条计划的生成完成通知。
func (s *Store) SetScheduleNotify(id string, notify bool) error {
	return s.updateSchedule(id, func(plan *Schedule) { plan.Notify = notify })
}

// RecordScheduleRun 记录一次执行结果，覆盖旧记录。
func (s *Store) RecordScheduleRun(id string, run ScheduleRun) error {
	return s.updateSchedule(id, func(plan *Schedule) {
		plan.LastRun = &run
	})
}

// MarkSchedulesSeen 记录应用最后一次在线时间，用于启动时判断错过窗口。
func (s *Store) MarkSchedulesSeen(at time.Time) error {
	file, err := s.Schedules()
	if err != nil {
		return err
	}
	file.AppLastSeenAt = at.Format(ScheduleTimeLayout)
	return writeJSON(s.schedulesPath(), file)
}

// updateSchedule 读改写一条计划，改动由 change 决定。
func (s *Store) updateSchedule(id string, change func(plan *Schedule)) error {
	file, err := s.Schedules()
	if err != nil {
		return err
	}
	idx := indexOfPlan(file.Plans, id)
	if idx < 0 {
		return fmt.Errorf("计划不存在: %s", id)
	}
	change(&file.Plans[idx])
	file.Plans[idx].UpdatedAt = time.Now().Format(ScheduleTimeLayout)
	return writeJSON(s.schedulesPath(), file)
}

// indexOfPlan 返回计划在列表中的下标，找不到返回 -1。
func indexOfPlan(plans []Schedule, id string) int {
	for i, plan := range plans {
		if plan.ID == id {
			return i
		}
	}
	return -1
}

// newPlanID 生成 pl_ 前缀的随机 id。
func newPlanID() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		// 极端情况下退回时间戳，保证 id 不为空。
		return "pl_" + strings.ReplaceAll(time.Now().Format("150405.000"), ".", "")
	}
	return "pl_" + hex.EncodeToString(buf)
}
