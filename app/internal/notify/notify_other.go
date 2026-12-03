//go:build !windows

package notify

import "errors"

// ProtocolScheme 与 Windows 版保持一致，供上层识别启动参数里是不是通知回链。
const ProtocolScheme = "gitreport"

// errUnsupported 是当前平台没有系统通知实现时返回的错误。
var errUnsupported = errors.New("当前平台不支持系统通知")

// CreateReportURL 在非 Windows 平台没有通知可点，返回空串。
func CreateReportURL(reportPath string) string { return "" }

// ReportPathFromURL 在非 Windows 平台没有协议回调，返回空串。
func ReportPathFromURL(raw string) string { return "" }

// Setup 在非 Windows 平台无事可做。
func Setup(iconPath string) error { return nil }

// Send 在非 Windows 平台直接报错，让对方按推送失败记录。
func Send(msg Message) error { return errUnsupported }
