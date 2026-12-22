package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/generate"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// maxQueue 是调度任务排队上限，超出后新任务直接丢弃并留日志。
const maxQueue = 3

// scheduleWarningReasonLimit 是计划任务执行记录里会话警告的最大字符数。
const scheduleWarningReasonLimit = 200

// schedJob 是排队等待执行的一次计划任务。
type schedJob struct {
	planID string
	cardID string
	kind   collect.Kind
	day    time.Time
	// notify 记录这条计划是否要求生成完成后弹通知。
	notify bool
}

// ListSchedules 返回全部计划。
func (a *App) ListSchedules() ([]store.Schedule, error) {
	file, err := a.st.Schedules()
	if err != nil {
		return []store.Schedule{}, err
	}
	return file.Plans, nil
}

// SaveSchedule 新建或更新一条计划，返回落盘后的结果（含新分配的 id）。
func (a *App) SaveSchedule(plan store.Schedule) (store.Schedule, error) {
	saved, err := a.st.SaveSchedule(plan)
	if err != nil {
		return store.Schedule{}, err
	}
	a.emitSchedulesChanged()
	return saved, nil
}

// DeleteSchedule 删除一条计划。
func (a *App) DeleteSchedule(id string) error {
	if err := a.st.DeleteSchedule(id); err != nil {
		return err
	}
	a.emitSchedulesChanged()
	return nil
}

// SetScheduleEnabled 开关一条计划。
func (a *App) SetScheduleEnabled(id string, enabled bool) error {
	if err := a.st.SetScheduleEnabled(id, enabled); err != nil {
		return err
	}
	a.emitSchedulesChanged()
	return nil
}

// SetScheduleNotify 开关一条计划的生成完成通知。
func (a *App) SetScheduleNotify(id string, notify bool) error {
	if err := a.st.SetScheduleNotify(id, notify); err != nil {
		return err
	}
	a.emitSchedulesChanged()
	return nil
}

// runScheduled 是调度器的回调：把到点的计划放进队列，由队列串行执行。
func (a *App) runScheduled(plan store.Schedule, day time.Time) {
	kind, err := collect.ParseKind(plan.Kind)
	if err != nil {
		a.recordScheduleRun(plan.ID, "", time.Now(), "failed", err.Error(), "")
		return
	}

	job := schedJob{planID: plan.ID, cardID: plan.CardID, kind: kind, day: day, notify: plan.Notify}
	if !a.enqueue(job) {
		// 队列满了只留痕，不打扰用户
		a.appendLog("schedule queue full, dropped plan=" + plan.ID)
	}
}

// enqueue 把任务放到队尾并确保消费协程在跑。
func (a *App) enqueue(job schedJob) bool {
	a.queueMu.Lock()
	if len(a.queue) >= maxQueue {
		a.queueMu.Unlock()
		return false
	}
	a.queue = append(a.queue, job)
	startConsumer := !a.queueRunning
	if startConsumer {
		a.queueRunning = true
	}
	a.queueMu.Unlock()

	if startConsumer {
		go a.consumeQueue()
	}
	return true
}

// consumeQueue 串行执行队列里的任务；遇到手动任务正在跑时等它结束再继续。
func (a *App) consumeQueue() {
	for {
		a.queueMu.Lock()
		if len(a.queue) == 0 {
			a.queueRunning = false
			a.queueMu.Unlock()
			return
		}
		job := a.queue[0]
		a.queue = a.queue[1:]
		a.queueMu.Unlock()

		// 手动任务优先：撞上 ErrBusy 就把任务放回队头，等一会儿重试
		if err := a.executeJob(job); errors.Is(err, generate.ErrBusy) {
			a.queueMu.Lock()
			a.queue = append([]schedJob{job}, a.queue...)
			a.queueMu.Unlock()
			time.Sleep(2 * time.Second)
		}
	}
}

// executeJob 跑完一次计划任务并写回执行结果。
func (a *App) executeJob(job schedJob) error {
	startedAt := time.Now()
	genRes, err := a.Generate(job.cardID, string(job.kind), job.day.Format("2006-01-02"))
	rec := genRes.Report
	warnings := genRes.Warnings

	result := "ok"
	reason := ""
	reportPath := ""
	switch {
	case err == nil:
		if card, ok := a.st.Card(job.cardID); ok {
			reportPath = a.st.ReportPath(card.ReportDir, rec.Date, rec.Kind)
		}
		if len(warnings) > 0 {
			reason = scheduleSessionWarningReason(warnings)
		}
	case errors.Is(err, context.Canceled):
		result = "cancelled"
		reason = "生成被取消"
	default:
		result = "failed"
		reason = err.Error()
	}

	a.recordScheduleRun(job.planID, job.day.Format(store.ScheduleTimeLayout), startedAt, result, reason, reportPath)
	if err != nil && !errors.Is(err, generate.ErrBusy) {
		a.appendLog("schedule run plan=" + job.planID + " result=" + result + " reason=" + reason)
	} else if err == nil && len(warnings) > 0 {
		// 会话读取失败不阻断计划生成，但要在日志里留下和 run.reason 一致的简短警告。
		a.appendLog("schedule run plan=" + job.planID + " result=ok reason=" + reason)
	}
	// 撞上手动任务时会退回队头重试，这一次不算数，不能发通知。
	if job.notify && !errors.Is(err, generate.ErrBusy) {
		a.sendReportNotification(job, rec, reportPath, err)
	}
	return err
}

// scheduleSessionWarningReason 把会话读取警告压成计划执行记录与日志能放下的一行摘要。
func scheduleSessionWarningReason(warnings []string) string {
	if len(warnings) == 0 {
		return ""
	}
	return truncateRunes("会话读取警告："+strings.Join(warnings, "；"), scheduleWarningReasonLimit)
}

// recordScheduleRun 把一次执行结果写进 schedules.json，并通知前端刷新。
func (a *App) recordScheduleRun(planID, scheduledFor string, startedAt time.Time, result, reason, reportPath string) {
	if planID == "" {
		return
	}
	finishedAt := time.Now().Format(store.ScheduleTimeLayout)
	run := store.ScheduleRun{
		ScheduledFor: scheduledFor,
		StartedAt:    startedAt.Format(store.ScheduleTimeLayout),
		FinishedAt:   finishedAt,
		Result:       result,
		Reason:       reason,
		ReportPath:   reportPath,
	}
	if err := a.st.RecordScheduleRun(planID, run); err != nil {
		a.appendLog("record schedule run failed plan=" + planID + " err=" + err.Error())
	}
	a.emitSchedulesChanged()
}

// emitSchedulesChanged 通知前端计划数据变了。
func (a *App) emitSchedulesChanged() {
	if a.ctx == nil {
		return
	}
	wruntime.EventsEmit(a.ctx, "schedule:changed", nil)
}

// appendLog 往应用日志追加一行，用于记录错过窗口、队列溢出这类只该留痕的事件。
func (a *App) appendLog(line string) {
	f, err := os.OpenFile(filepath.Join(a.st.Root(), "app.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(time.Now().Format(time.RFC3339) + " " + line + "\n")
}
