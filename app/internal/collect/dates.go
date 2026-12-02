package collect

import "time"

// DateRange 表示一次采集覆盖的日期区间，首尾都含。
type DateRange struct {
	Start time.Time
	End   time.Time
}

// ResolveRange 按日报与周报的规则算出区间。
// 日报只取当天；周报从当天回溯到最近一个周一，且不早于 day-(days-1)，
// days 小于等于 0 时视为不截断。
func ResolveRange(kind Kind, day time.Time, days int) DateRange {
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	if kind != KindWeekly {
		return DateRange{Start: day, End: day}
	}
	start := day
	for start.Weekday() != time.Monday {
		start = start.AddDate(0, 0, -1)
	}
	if days > 0 {
		if earliest := day.AddDate(0, 0, -(days - 1)); earliest.After(start) {
			start = earliest
		}
	}
	return DateRange{Start: start, End: day}
}
