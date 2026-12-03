package store

import (
	"os"
	"path/filepath"
)

const (
	// pushHistoryFileName 是推送记录的落盘文件名。
	pushHistoryFileName = "push-history.json"
	// pushHistoryVersion 是推送记录的格式版本，以后改结构时靠它判断。
	pushHistoryVersion = 1
	// pushHistoryPerPlan 是每条计划最多保留的推送记录条数，超出后丢最旧的。
	pushHistoryPerPlan = 20
	// PushResultOK 表示这次通知确实推出去了。
	PushResultOK = "ok"
	// PushResultFailed 表示这次通知没推出去。
	PushResultFailed = "failed"
)

// PushRecord 是一条推送结果记录，按计划号分组保存在 push-history.json 里。
type PushRecord struct {
	// At 是这次推送发生的时间。
	At string `json:"at"`
	// PlanID 是计划编号，记录按它分组。
	PlanID string `json:"planId"`
	// ReportDate 是被推送报告的日期部分。
	ReportDate string `json:"reportDate"`
	// ReportPath 是被推送报告的完整路径，重试时直接用它。
	ReportPath string `json:"reportPath"`
	// Result 是 PushResultOK 或 PushResultFailed。
	Result string `json:"result"`
	// Reason 是推送失败的原因，成功时为空。
	Reason string `json:"reason"`
	// Channel 是推送通道名，目前固定是 windows-toast。
	Channel string `json:"channel"`
}

// PushHistory 是 push-history.json 的整体结构。
type PushHistory struct {
	Version int          `json:"version"`
	Records []PushRecord `json:"records"`
}

// pushHistoryPath 返回推送记录文件的绝对路径。
func (s *Store) pushHistoryPath() string {
	return filepath.Join(s.root, pushHistoryFileName)
}

// PushHistory 读出全部推送记录，文件不存在时返回空状态。
func (s *Store) PushHistory() (PushHistory, error) {
	out := PushHistory{Version: pushHistoryVersion, Records: []PushRecord{}}
	err := readJSON(s.pushHistoryPath(), &out)
	if os.IsNotExist(err) {
		// 还没推送过任何东西，文件不存在是正常状态而不是错误。
		err = nil
	}
	if out.Version == 0 {
		out.Version = pushHistoryVersion
	}
	if out.Records == nil {
		out.Records = []PushRecord{}
	}
	return out, err
}

// AppendPushRecord 追加一条推送记录，并按计划号把每组裁剪到最近 20 条。
func (s *Store) AppendPushRecord(rec PushRecord) error {
	file, _ := s.PushHistory()
	file.Version = pushHistoryVersion
	file.Records = append(file.Records, rec)

	// 从最新往旧数，每个计划号只留前 pushHistoryPerPlan 条，其余丢掉。
	kept := make([]PushRecord, 0, len(file.Records))
	seen := make(map[string]int)
	for i := len(file.Records) - 1; i >= 0; i-- {
		id := file.Records[i].PlanID
		seen[id]++
		if seen[id] <= pushHistoryPerPlan {
			kept = append(kept, file.Records[i])
		}
	}
	// 上面是倒序收集的，翻转回时间顺序再落盘。
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	file.Records = kept
	return writeJSON(s.pushHistoryPath(), file)
}
