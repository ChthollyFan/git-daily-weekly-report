package update

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// 语义版本必须按数字比较，字符串比较会把 0.10.0 判成比 0.9.0 旧。
func TestCompareVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.10.0", "0.9.0", 1},
		{"0.9.0", "0.10.0", -1},
		{"0.1.0", "0.1.0", 0},
		{"v0.2.0", "0.1.0", 1},
		{"1.0", "1.0.0", 0},
	}
	for _, c := range cases {
		if got := compareVersion(c.a, c.b); got != c.want {
			t.Fatalf("compareVersion(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// 只有 app-v 前缀、且带 GitReport.exe 资产的 release 才算数，取其中版本最高的一个。
func TestCheckPicksHighestAppRelease(t *testing.T) {
	body := `[
	  {"tag_name":"app-v0.2.0","body":"修复若干问题","assets":[{"name":"GitReport.exe","browser_download_url":"https://example.com/0.2.0.exe"}]},
	  {"tag_name":"app-v0.10.0","body":"新增检查更新","assets":[{"name":"GitReport.exe","browser_download_url":"https://example.com/0.10.0.exe"}]},
	  {"tag_name":"v1.5.0","assets":[]}
	]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	info, err := c.Check(context.Background(), "o", "r", "0.1.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !info.HasUpdate {
		t.Fatal("want HasUpdate true")
	}
	if info.Latest != "0.10.0" {
		t.Fatalf("Latest = %q, want 0.10.0", info.Latest)
	}
	if info.DownloadURL != "https://example.com/0.10.0.exe" {
		t.Fatalf("DownloadURL = %q", info.DownloadURL)
	}
	if info.Notes != "新增检查更新" {
		t.Fatalf("Notes = %q", info.Notes)
	}
}

// 已是最新时 HasUpdate 必须为假，但仍要回传最新版本号供界面显示。
func TestCheckUpToDate(t *testing.T) {
	body := `[{"tag_name":"app-v0.10.0","body":"x","assets":[{"name":"GitReport.exe","browser_download_url":"https://example.com/a.exe"}]}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	info, err := c.Check(context.Background(), "o", "r", "0.10.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info.HasUpdate {
		t.Fatal("want HasUpdate false")
	}
	if info.Latest != "0.10.0" {
		t.Fatalf("Latest = %q", info.Latest)
	}
}

// 没有发布过任何 app-v release 时不能报错，界面显示「未发现可用版本」。
func TestCheckNoReleases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	info, err := c.Check(context.Background(), "o", "r", "0.1.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info.Latest != "" || info.HasUpdate {
		t.Fatalf("want empty latest, got %+v", info)
	}
}

// 带 app-v 前缀但没有 GitReport.exe 资产的 release 必须跳过，否则下载按钮会指向空地址。
func TestCheckSkipsReleaseWithoutAsset(t *testing.T) {
	body := `[
	  {"tag_name":"app-v0.3.0","assets":[{"name":"other.zip","browser_download_url":"https://example.com/o.zip"}]},
	  {"tag_name":"app-v0.2.0","assets":[{"name":"GitReport.exe","browser_download_url":"https://example.com/0.2.0.exe"}]}
	]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	info, err := c.Check(context.Background(), "o", "r", "0.1.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info.Latest != "0.2.0" {
		t.Fatalf("Latest = %q, want 0.2.0", info.Latest)
	}
}

// GitHub 返回非 200 时要给出可读错误，不能把 JSON 解析失败原样抛给界面。
func TestCheckHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"rate limit exceeded"}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	_, err := c.Check(context.Background(), "o", "r", "0.1.0")
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), "403") {
		t.Fatalf("error should mention status, got %v", err)
	}
}

// 慢速服务器总耗时超过旧的 20 秒总超时；修复后应完整下完并持续上报进度。
func TestDownloadSurvivesSlowServer(t *testing.T) {
	if testing.Short() {
		t.Skip("慢速下载测试约 22 秒")
	}
	const chunkSize = 1024
	const chunkCount = 3
	const gap = 11 * time.Second
	payload := bytes.Repeat([]byte{'a'}, chunkSize)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(chunkSize*chunkCount))
		for i := 0; i < chunkCount; i++ {
			_, _ = w.Write(payload)
			w.(http.Flusher).Flush()
			if i < chunkCount-1 {
				time.Sleep(gap)
			}
		}
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "slow.exe")
	c := NewClient()
	var mu sync.Mutex
	var progress []int64
	c.OnProgress = func(done, total int64) {
		mu.Lock()
		progress = append(progress, done)
		mu.Unlock()
	}
	if err := c.DownloadFromSources(context.Background(), []Source{{Name: "慢速", URL: srv.URL}}, dest, ""); err != nil {
		t.Fatalf("慢速下载不应失败：%v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取下载结果：%v", err)
	}
	if len(got) != chunkSize*chunkCount {
		t.Fatalf("文件长度 = %d，want %d", len(got), chunkSize*chunkCount)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(progress) < 2 {
		t.Fatalf("进度回调次数 = %d，至少应有 2 次", len(progress))
	}
}

// 服务器只发一半就断开时，下载必须报错且不留下半截文件。
func TestDownloadTruncatedLeavesNoFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1024")
		_, _ = w.Write(bytes.Repeat([]byte{'a'}, 512))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "part.exe")
	if err := NewClient().DownloadFromSources(context.Background(), []Source{{Name: "截断", URL: srv.URL}}, dest, ""); err == nil {
		t.Fatal("截断的下载应返回错误")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("失败后不应留下目标文件，stat err = %v", err)
	}
}

// 系统代理的 ProxyServer 既可能是「host:port」，也可能是「https=...;http=...」形式。
func TestParseProxyServer(t *testing.T) {
	cases := []struct {
		enable uint64
		server string
		want   string
	}{
		{1, "127.0.0.1:7890", "http://127.0.0.1:7890"},
		{1, "http=127.0.0.1:7890;https=127.0.0.1:7891", "http://127.0.0.1:7891"},
		{1, "socks=127.0.0.1:7891;https=127.0.0.1:7890", "http://127.0.0.1:7890"},
		{0, "127.0.0.1:7890", ""},
		{1, "   ", ""},
	}
	for _, c := range cases {
		got := parseProxyServer(c.enable, c.server)
		if c.want == "" {
			if got != nil {
				t.Fatalf("parseProxyServer(%d, %q) = %v，want nil", c.enable, c.server, got)
			}
			continue
		}
		if got == nil || got.String() != c.want {
			t.Fatalf("parseProxyServer(%d, %q) = %v，want %s", c.enable, c.server, got, c.want)
		}
	}
}

// 设置页里自定义代理的几种写法都要能解析；非法输入返回 nil，交给上层回退直连。
func TestParseProxy(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"http", "http://127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"https", "https://127.0.0.1:7890", "https://127.0.0.1:7890"},
		{"socks5", "socks5://127.0.0.1:7891", "socks5://127.0.0.1:7891"},
		{"裸地址", "127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"带空白", "  127.0.0.1:7890  ", "http://127.0.0.1:7890"},
		{"空串", "", ""},
		{"全空白", "   ", ""},
		{"不支持的协议", "ftp://127.0.0.1:21", ""},
		{"没有主机", "http://", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ParseProxy(c.in)
			if c.want == "" {
				if got != nil {
					t.Fatalf("ParseProxy(%q) = %v，want nil", c.in, got)
				}
				return
			}
			if got == nil || got.String() != c.want {
				t.Fatalf("ParseProxy(%q) = %v，want %s", c.in, got, c.want)
			}
		})
	}
}

// off 直连、custom 用用户填的地址、非法自定义地址回退直连。
func TestResolveProxy(t *testing.T) {
	if got := ResolveProxy("off", "http://127.0.0.1:7890"); got != nil {
		t.Fatalf("off 模式应直连，得到 %v", got)
	}
	if got := ResolveProxy("custom", "socks5://127.0.0.1:7891"); got == nil || got.String() != "socks5://127.0.0.1:7891" {
		t.Fatalf("custom 模式没取到自定义地址：%v", got)
	}
	if got := ResolveProxy("custom", "这不是地址"); got != nil {
		t.Fatalf("非法自定义地址应回退直连，得到 %v", got)
	}
	// auto 取本机系统代理，结果取决于环境，只要求调用不 panic
	_ = ResolveProxy("auto", "")
}

// 探测目标换成 httptest，避免测试真的去连 GitHub。
func TestProbeSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	res := Probe(context.Background(), nil, srv.URL)
	if !res.OK {
		t.Fatalf("直连探测应成功：%v", res.Err)
	}
}

// 代理不通时必须返回失败和错误信息，界面据此提示。
func TestProbeFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	proxy, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("解析代理地址：%v", err)
	}
	srv.Close() // 关掉后连接会被拒绝

	res := Probe(context.Background(), proxy, "http://example.com/")
	if res.OK {
		t.Fatal("代理不可用时探测不应成功")
	}
	if res.Err == "" {
		t.Fatal("探测失败时应带回错误信息")
	}
}

// HTTP 代理收到的是绝对 URI，用它判断请求确实走了代理。
func TestProbeViaProxy(t *testing.T) {
	var sawAbsolute bool
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAbsolute = r.URL.IsAbs()
		_, _ = w.Write([]byte("ok"))
	}))
	defer proxySrv.Close()

	proxy, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatalf("解析代理地址：%v", err)
	}

	res := Probe(context.Background(), proxy, "http://update.example.com/check")
	if !res.OK {
		t.Fatalf("经代理探测应成功：%v", res.Err)
	}
	if !sawAbsolute {
		t.Fatal("请求没有经过代理：代理收到的不是绝对 URI")
	}
}

// Check 必须用 Client.Proxy 指定的代理，否则设置页里选的代理对检查更新无效。
func TestCheckUsesClientProxy(t *testing.T) {
	var sawAbsolute bool
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAbsolute = r.URL.IsAbs()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer proxySrv.Close()

	proxy, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatalf("解析代理地址：%v", err)
	}

	c := &Client{BaseURL: "http://github.example", Proxy: proxy}
	if _, err := c.Check(context.Background(), "ChthollyFan", "git-daily-weekly-report", "0.1.0"); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !sawAbsolute {
		t.Fatal("Check 没有经过 Client.Proxy 指定的代理")
	}
}
