//go:build !windows

package update

import "net/url"

// SystemProxyURL 在非 Windows 平台沿用代理环境变量。
func SystemProxyURL() *url.URL {
	return envProxyURL()
}
