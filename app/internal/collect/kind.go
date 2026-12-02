package collect

import "fmt"

// Kind 是报告类型：日报或周报。
type Kind string

const (
	KindDaily  Kind = "daily"
	KindWeekly Kind = "weekly"
)

// ParseKind 把命令行或存档目录里读到的字符串转成 Kind。
func ParseKind(s string) (Kind, error) {
	switch Kind(s) {
	case KindDaily:
		return KindDaily, nil
	case KindWeekly:
		return KindWeekly, nil
	}
	return "", fmt.Errorf("未知的报告类型 %q，只能是 daily 或 weekly", s)
}
