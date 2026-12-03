// Package schedule 负责按计划判断「什么时候该生成报告」，具体怎么生成由外部回调决定。
package schedule

import (
	"context"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
)

const (
	// tickInterval 是调度器轮询系统时间的间隔；比分钟粒度小，保证不会漏掉某一分钟。
	tickInterval = 30 * time.Second

	// fireWindow 是允许触发的迟到窗口：应用卡顿或刚启动几十秒内仍算赶上这一班。
	fireWindow = 60 * time.Second
)

// Scheduler 按计划触发报告生成。
type Scheduler struct {
	store         *store.Store
	run           func(plan store.Schedule, day time.Time)
	pluginEnabled func() bool
	logf          func(line string)
	now           func() time.Time

	// fired 记录本轮进程里已经触发过的「计划 + 时刻」，避免同一次计划被重复触发。
	fired map[string]bool
	// missed 记录已经写过错过日志的计划时刻，避免重复刷日志。
	missed map[string]bool
}

// New 建一个调度器；run 会在计划到点后于独立 goroutine 里被调用。
func New(st *store.Store, run func(plan store.Schedule, day time.Time)) *Scheduler {
	return &Scheduler{
		store: st,
		run:   run,
		now:   time.Now,
		fired: map[string]bool{},
		missed: map[string]bool{},
	}
}

// SetPluginEnabled 注入插件开关判断；插件没启用时整轮不触发。
func (s *Scheduler) SetPluginEnabled(fn func() bool) { s.pluginEnabled = fn }

// SetLogf 注入日志输出，用于记录错过窗口这类只该留痕的事件。
func (s *Scheduler) SetLogf(fn func(line string)) { s.logf = fn }

// SetNow 注入时间源，测试用。
func (s *Scheduler) SetNow(fn func() time.Time) { s.now = fn }

// Run 启动轮询，直到 ctx 结束。
func (s *Scheduler) Run(ctx context.Context) {
	s.ReportMissed(s.now())

	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Tick(s.now())
		}
	}
}

// Tick 检查一次是否有计划到点，到了就交给 run。
func (s *Scheduler) Tick(now time.Time) {
	if s.pluginEnabled != nil && !s.pluginEnabled() {
		return
	}
	file, err := s.store.Schedules()
	if err != nil {
		return
	}

	for _, plan := range s.pluginEligiblePlans(file.Plans) {
		slot := slotAt(plan, now)
		if slot.IsZero() || now.Sub(slot) > fireWindow {
			continue
		}
		key := plan.ID + "|" + slot.Format(store.ScheduleTimeLayout)
		if s.fired[key] {
			continue
		}
		// 上一次已经为这个时刻跑过（例如进程重启后），不再重复。
		if plan.LastRun != nil && plan.LastRun.ScheduledFor == slot.Format(store.ScheduleTimeLayout) {
			continue
		}
		s.fired[key] = true
		day := slot
		trigger := plan
		go s.run(trigger, day)
	}
}

// ReportMissed 在启动时检查每个计划最近一个时刻是否已经错过，错过的只写日志不补跑。
func (s *Scheduler) ReportMissed(now time.Time) {
	file, err := s.store.Schedules()
	if err != nil {
		return
	}

	for _, plan := range s.pluginEligiblePlans(file.Plans) {
		slot := slotAt(plan, now)
		if slot.IsZero() || now.Sub(slot) <= fireWindow {
			continue
		}
		stamp := slot.Format(store.ScheduleTimeLayout)
		if plan.LastRun != nil && plan.LastRun.ScheduledFor == stamp {
			continue
		}
		key := plan.ID + "|" + stamp
		if s.missed[key] {
			continue
		}
		s.missed[key] = true
		if s.logf != nil {
			s.logf("plan=" + plan.ID + " missed scheduledFor=" + stamp)
		}
	}
}

// pluginEligiblePlans 过滤出「开着且卡片还在」的计划。
func (s *Scheduler) pluginEligiblePlans(plans []store.Schedule) []store.Schedule {
	out := make([]store.Schedule, 0, len(plans))
	for _, plan := range plans {
		if !plan.Enabled {
			continue
		}
		if _, ok := s.store.Card(plan.CardID); !ok {
			continue
		}
		out = append(out, plan)
	}
	return out
}

// slotAt 返回不晚于 now 的最近一个计划时刻，跨日与跨周都由它统一处理。
// Weekdays 为空表示每天都跑（日报默认如此），否则只在勾选的星期几触发。
func slotAt(plan store.Schedule, now time.Time) time.Time {
	base := time.Date(now.Year(), now.Month(), now.Day(), plan.Hour, plan.Minute, 0, 0, now.Location())
	if len(plan.Weekdays) == 0 {
		if base.After(now) {
			return base.AddDate(0, 0, -1)
		}
		return base
	}
	want := make(map[int]bool, len(plan.Weekdays))
	for _, day := range plan.Weekdays {
		// 计划里的 1-7 是 ISO 星期（周一为 1），Go 的 Weekday 周日为 0，这里做一次换算。
		want[day%7] = true
	}
	// 一周最多往前找 7 天；当天的时刻还没到就从昨天开始算。
	for i := 0; i < 7; i++ {
		day := base.AddDate(0, 0, -i)
		if i == 0 && base.After(now) {
			continue
		}
		if want[int(day.Weekday())] {
			return day
		}
	}
	return base.AddDate(0, 0, -7)
}
