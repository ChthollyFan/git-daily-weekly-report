//go:build windows

package update

import (
	"net/url"

	"golang.org/x/sys/windows/registry"
)

const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// SystemProxyURL 读取 Windows「使用系统代理设置」。
// Go 的 http.ProxyFromEnvironment 只读环境变量，不读系统代理，开了代理软件也照旧直连。
// 未开启代理或 ProxyOverride 为「*」时返回 nil，表示直连。
func SystemProxyURL() *url.URL {
	key, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return envProxyURL()
	}
	defer key.Close()

	enable, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil {
		return envProxyURL()
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil {
		return nil
	}
	proxy := parseProxyServer(enable, server)
	if proxy == nil {
		return nil
	}
	if override, _, err := key.GetStringValue("ProxyOverride"); err == nil && shouldBypass(override) {
		return nil
	}
	return proxy
}
