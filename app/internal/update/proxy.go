package update

import (
	"net/url"
	"os"
	"strings"
)

// ParseProxy 解析设置页里填的代理地址，支持 http/https/socks5 与省略协议的 host:port。
// 地址不可用时返回 nil，调用方回退直连，避免一个笔误让更新完全不可用。
func ParseProxy(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	// 省略协议时补 http://，否则 url.Parse 会把整串当成 scheme
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	// 中文、空白之类的输入不是代理地址；url.Parse 不校验主机字符，这里补一道
	for _, r := range u.Host {
		if r <= 0x20 || r >= 0x7f {
			return nil
		}
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5":
		return u
	}
	return nil
}

// ResolveProxy 把设置里的代理模式折算成实际代理地址：
// auto 跟随系统代理，off 直连，custom 用用户填的地址。
func ResolveProxy(mode, custom string) *url.URL {
	switch mode {
	case "off":
		return nil
	case "custom":
		return ParseProxy(custom)
	default:
		return SystemProxyURL()
	}
}

// envProxyURL 读取代理环境变量，注册表不可用时兜底。
func envProxyURL() *url.URL {
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if u := ParseProxy(os.Getenv(key)); u != nil {
			return u
		}
	}
	return nil
}

// parseProxyServer 解析注册表 ProxyServer 的两种写法：
// 「127.0.0.1:7890」或「http=host:port;https=host:port;socks=host:port」。
// 下载走 https，因此按 https、http、socks 的顺序取；返回 nil 表示不使用代理。
func parseProxyServer(enable uint64, server string) *url.URL {
	if enable == 0 {
		return nil
	}
	server = strings.TrimSpace(server)
	if server == "" {
		return nil
	}
	parts := map[string]string{}
	if strings.Contains(server, "=") {
		for _, item := range strings.Split(server, ";") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			kv := strings.SplitN(item, "=", 2)
			if len(kv) == 2 {
				parts[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.TrimSpace(kv[1])
			}
		}
	} else {
		parts["http"] = server
	}
	addr := parts["https"]
	if addr == "" {
		addr = parts["http"]
	}
	if addr == "" {
		addr = parts["socks"]
	}
	if addr == "" {
		return nil
	}
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

// shouldBypass 处理 ProxyOverride 中的「*」直连规则。
// 其余通配写法（如 *.local）不展开匹配，避免误判导致该走代理的请求被直连。
func shouldBypass(override string) bool {
	for _, item := range strings.Split(override, ";") {
		if strings.TrimSpace(item) == "*" {
			return true
		}
	}
	return false
}
