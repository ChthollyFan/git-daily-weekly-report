package store

import "time"

// nowString 返回 RFC3339 格式的当前时间，用作卡片创建时间。
func nowString() string {
	return time.Now().Format(time.RFC3339)
}
