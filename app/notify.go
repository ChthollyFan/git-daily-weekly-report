package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/notify"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/store"
	"github.com/wailsapp/wails/v2/pkg/options"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// notifyBodyLimit 是通知正文最多保留的字符数。
//
// Windows 的通知标题加正文合计只有四行，超出的部分会被系统直接截断且不带省略号，
// 所以这里先自己裁到大约三行的长度。
const notifyBodyLimit = 120

// TestNotification 发一条测试通知，让用户确认系统通知通道是通的。
func (a *App) TestNotification() error {
	msg := notify.Message{
		Title: "GitReport 通知测试",
		Body:  "能看到这条消息，说明系统通知已经打通。",
	}
	if err := notify.Send(msg); err != nil {
		a.appendLog("test notification failed: " + err.Error())
		return err
	}
	return nil
}

// ListPushHistory 返回某条计划的推送记录，最新的在前。
func (a *App) ListPushHistory(planID string) ([]store.PushRecord, error) {
	file, err := a.st.PushHistory()
	if err != nil {
		return []store.PushRecord{}, err
	}
	out := make([]store.PushRecord, 0, len(file.Records))
	for i := len(file.Records) - 1; i >= 0; i-- {
		if planID != "" && file.Records[i].PlanID != planID {
			continue
		}
		out = append(out, file.Records[i])
	}
	return out, nil
}

// RetryPush 对一份已经存在的报告重发通知，不重新生成报告。
func (a *App) RetryPush(planID string, reportPath string) error {
	if reportPath == "" {
		return errors.New("报告文件已不存在，无法重试")
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return errors.New("报告文件已不存在，无法重试")
	}

	msg := notify.Message{
		Title:     a.planTitle(planID, "报告"),
		Body:      notifySummary(string(data)),
		ActionURL: notify.CreateReportURL(reportPath),
	}
	a.deliverNotification(planID, reportDate(reportPath), reportPath, msg)
	return nil
}

// planTitle 拼出「日报已生成 · 卡片名」这样的通知标题。
func (a *App) planTitle(planID string, suffix string) string {
	name := "报告"
	if file, err := a.st.Schedules(); err == nil {
		for _, plan := range file.Plans {
			if plan.ID != planID {
				continue
			}
			if card, ok := a.st.Card(plan.CardID); ok {
				name = card.Name
			}
			kindText := "日报"
			if plan.Kind == store.ScheduleKindWeekly {
				kindText = "周报"
			}
			return kindText + suffix + " · " + name
		}
	}
	return "报告" + suffix + " · " + name
}

// sendReportNotification 在计划生成成功后推一条通知，失败则记一条失败通知。
func (a *App) sendReportNotification(job schedJob, rec store.Report, reportPath string, runErr error) {
	kindText := "日报"
	if job.kind == collect.KindWeekly {
		kindText = "周报"
	}
	name := "报告"
	if card, ok := a.st.Card(job.cardID); ok {
		name = card.Name
	}

	var msg notify.Message
	if runErr == nil {
		msg = notify.Message{
			Title: kindText + "已生成 · " + name,
			Body:  notifySummary(rec.Body),
		}
		if reportPath != "" {
			msg.ActionURL = notify.CreateReportURL(reportPath)
		}
	} else {
		msg = notify.Message{
			Title: kindText + "生成失败 · " + name,
			Body:  truncateRunes(runErr.Error(), notifyBodyLimit),
		}
	}
	a.deliverNotification(job.planID, rec.Date, reportPath, msg)
}

// deliverNotification 推一条通知并把结果记进推送记录。
//
// 推送失败不能再靠通知本身告知用户（通知都没出去），只能留在记录里让界面显示。
func (a *App) deliverNotification(planID, reportDate, reportPath string, msg notify.Message) {
	result := store.PushResultOK
	reason := ""
	if err := notify.Send(msg); err != nil {
		result = store.PushResultFailed
		reason = err.Error()
		a.appendLog("notify failed plan=" + planID + " err=" + reason)
	}

	rec := store.PushRecord{
		At:         time.Now().Format(store.ScheduleTimeLayout),
		PlanID:     planID,
		ReportDate: reportDate,
		ReportPath: reportPath,
		Result:     result,
		Reason:     reason,
		Channel:    notify.ChannelName,
	}
	if err := a.st.AppendPushRecord(rec); err != nil {
		a.appendLog("record push failed plan=" + planID + " err=" + err.Error())
	}
	a.emitSchedulesChanged()
}

// notifySummary 从报告正文里挑一句能当摘要的话，跳过大标题和分隔线。
func notifySummary(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "---") {
			continue
		}
		return truncateRunes(line, notifyBodyLimit)
	}
	return "报告已生成，点击查看"
}

// truncateRunes 按字符数截断，避免把中文截成半个。
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// reportDate 从报告文件名里取回日期部分，取不到就返回空串。
func reportDate(reportPath string) string {
	name := reportPath
	if idx := strings.LastIndexAny(name, `\/`); idx >= 0 {
		name = name[idx+1:]
	}
	if len(name) < 10 {
		return ""
	}
	return name[:10]
}

// onSecondInstance 处理「已经有窗口在跑」时的第二次启动。
//
// 点通知会用 gitreport:// 再拉起一次进程，单实例锁把它转到这个回调里，
// 所以这里只需要把已有窗口叫出来，再打开对应的报告。
func (a *App) onSecondInstance(data options.SecondInstanceData) {
	for _, arg := range data.Args {
		if strings.HasPrefix(arg, notify.ProtocolScheme+"://") {
			a.openReportByURL(arg)
			return
		}
	}
	if a.ctx != nil {
		wruntime.WindowShow(a.ctx)
	}
}

// openReportByURL 把通知回链里的报告路径还原成前端认识的卡片与日期，再让窗口显示它。
func (a *App) openReportByURL(rawURL string) {
	reportPath := notify.ReportPathFromURL(rawURL)
	if reportPath == "" {
		return
	}

	dir := filepath.Dir(reportPath)
	name := strings.TrimSuffix(filepath.Base(reportPath), filepath.Ext(reportPath))
	// 文件名形如 2026-12-03-daily，日期本身就带短横线，所以从最后一个短横线切。
	idx := strings.LastIndex(name, "-")
	if idx <= 0 {
		return
	}
	date, kind := name[:idx], name[idx+1:]

	cards, err := a.st.Cards()
	if err != nil || a.ctx == nil {
		return
	}
	for _, card := range cards {
		if !strings.EqualFold(filepath.Dir(a.st.ReportPath(card.ReportDir, date, kind)), dir) {
			continue
		}
		wruntime.WindowShow(a.ctx)
		wruntime.EventsEmit(a.ctx, "report:open", map[string]string{
			"cardId": card.ID,
			"date":   date,
			"type":   kind,
		})
		return
	}
}
