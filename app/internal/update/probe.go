package update

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// defaultProbeTarget 是设置页「测试」按钮默认探测的地址，与检查更新走同一个域名。
const defaultProbeTarget = "https://api.github.com/"

// probeTimeout 是单次探测的上限：探测要尽快给出结论，不能像下载那样无限等。
const probeTimeout = 10 * time.Second

// ProbeResult 是一次连通性探测的结果，字段直接给界面用。
type ProbeResult struct {
	OK  bool   `json:"ok"`
	MS  int64  `json:"ms"`
	Err string `json:"err"`
}

/**
 * @brief 用指定代理访问目标地址，验证代理是否真的可用
 * @param ctx 上层上下文，用于取消
 * @param proxy 要测试的代理，nil 表示直连
 * @param target 探测目标；为空时使用 GitHub API
 * @return 探测结果，失败时带上错误信息
 * @note 只读回 1KB 就断开，探测关心的是能否连上，不关心响应内容
 */
func Probe(ctx context.Context, proxy *url.URL, target string) ProbeResult {
	if strings.TrimSpace(target) == "" {
		target = defaultProbeTarget
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	client := (&Client{Proxy: proxy}).newHTTPClient(0)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return ProbeResult{Err: err.Error()}
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return ProbeResult{Err: err.Error()}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	return ProbeResult{OK: true, MS: time.Since(start).Milliseconds()}
}
