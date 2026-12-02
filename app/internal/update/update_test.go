package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
