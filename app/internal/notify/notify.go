// Package notify 负责把一条消息投递到操作系统通知中心。
//
// 目前只有 Windows 一个平台实现（见 notify_windows.go），其它平台是空实现，
// 保证跨平台编译不失败。
package notify

// ChannelName 是当前平台实现的通道名，会原样写进推送记录，方便以后加通道时区分。
const ChannelName = "windows-toast"

// Message 是一条要投递到通知中心的消息。
type Message struct {
	// Title 是通知标题，Windows 下最多显示两行，超出的部分会被系统直接截断。
	Title string
	// Body 是通知正文，Windows 下标题加正文合计最多四行。
	Body string
	// ActionURL 是用户点击通知后要打开的地址；留空表示点击只关闭通知。
	ActionURL string
}
