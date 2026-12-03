//go:build windows

package notify

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"git.sr.ht/~jackmordaunt/go-toast/v2"
	"golang.org/x/sys/windows/registry"
)

const (
	// appID 是通知在系统里的来源标识，必须和注册表里登记的 AppUserModelId 一致。
	appID = "ChthollyFan.GitReport"
	// appDisplayName 是通知来源处显示的名字，直接用产品名而不是 AppID。
	appDisplayName = "GitReport"
	// ProtocolScheme 是点击通知后回调应用的私有协议。
	ProtocolScheme = "gitreport"
)

// CreateReportURL 把报告路径包成一个私有协议地址，供通知点击回调使用。
func CreateReportURL(reportPath string) string {
	return ProtocolScheme + "://open-report?path=" + url.QueryEscape(reportPath)
}

// ReportPathFromURL 从私有协议地址里取回报告路径；不是本协议的地址返回空串。
func ReportPathFromURL(raw string) string {
	prefix := ProtocolScheme + "://open-report?path="
	if !strings.HasPrefix(raw, prefix) {
		return ""
	}
	path, err := url.QueryUnescape(raw[len(prefix):])
	if err != nil {
		return ""
	}
	return path
}

// Setup 把应用登记进系统通知所需的注册表项。
//
// Windows 只在 AppUserModelId 下存在 DisplayName 时才真正显示通知，缺了它
// Push 不报错但屏幕上一片安静，所以启动时必须先调用一次。
func Setup(iconPath string) error {
	if err := setupAppID(iconPath); err != nil {
		return err
	}
	return setupProtocol()
}

// Send 把一条消息推进系统通知中心。
func Send(msg Message) error {
	n := toast.Notification{
		AppID: appID,
		Title: msg.Title,
		Body:  msg.Body,
	}
	// 只有给了地址才设协议激活，否则点通知会试图打开一个空地址。
	if msg.ActionURL != "" {
		n.ActivationType = toast.Protocol
		n.ActivationArguments = msg.ActionURL
	}
	if err := n.Push(); err != nil {
		return fmt.Errorf("推送通知失败: %w", err)
	}
	return nil
}

// setupAppID 在 HKCU 下登记 AppUserModelId 的显示名和图标。
func setupAppID(iconPath string) error {
	path := `SOFTWARE\Classes\AppUserModelId\` + appID
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开通知应用注册表项失败: %w", err)
	}
	defer key.Close()
	if err := key.SetStringValue("DisplayName", appDisplayName); err != nil {
		return fmt.Errorf("写入通知应用显示名失败: %w", err)
	}
	if iconPath != "" {
		if err := key.SetStringValue("IconUri", iconPath); err != nil {
			return fmt.Errorf("写入通知应用图标失败: %w", err)
		}
	}
	return nil
}

// setupProtocol 把 gitreport:// 注册到当前可执行文件，用户点通知时能唤醒本应用。
func setupProtocol() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位可执行文件失败: %w", err)
	}
	base := `SOFTWARE\Classes\` + ProtocolScheme
	key, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("注册通知协议失败: %w", err)
	}
	if err := key.SetStringValue("", "URL:"+appDisplayName+" 报告通知"); err != nil {
		key.Close()
		return fmt.Errorf("写入通知协议描述失败: %w", err)
	}
	if err := key.SetStringValue("URL Protocol", ""); err != nil {
		key.Close()
		return fmt.Errorf("写入通知协议标记失败: %w", err)
	}
	key.Close()

	cmdPath := base + `\shell\open\command`
	cmd, _, err := registry.CreateKey(registry.CURRENT_USER, cmdPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("注册通知协议命令失败: %w", err)
	}
	defer cmd.Close()
	if err := cmd.SetStringValue("", `"`+exe+`" "%1"`); err != nil {
		return fmt.Errorf("写入通知协议命令失败: %w", err)
	}
	return nil
}
