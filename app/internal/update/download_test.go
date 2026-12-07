package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 前面的入口全挂时必须继续试下一个，最后能下完就算成功。
func TestDownloadFallsBackToNextSource(t *testing.T) {
	body := []byte("hello-fallback")
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer good.Close()

	dest := filepath.Join(t.TempDir(), "GitReport.exe")
	c := &Client{}
	err := c.DownloadFromSources(context.Background(), []Source{
		{Name: "API 端点 + 代理", URL: bad.URL},
		{Name: "API 端点 + 直连", URL: bad.URL, Direct: true},
		{Name: "网页地址 + 代理", URL: good.URL},
	}, dest, "")
	if err != nil {
		t.Fatalf("多入口下载应成功，实际报错：%v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取下载结果：%v", err)
	}
	if string(got) != string(body) {
		t.Fatalf("内容 = %q, want %q", got, body)
	}
}

// 已经下了一半的 .part 要能续传：请求带 Range，只补剩下的字节。
func TestDownloadResumesPartFile(t *testing.T) {
	full := []byte(strings.Repeat("0123456789", 100))
	half := len(full) / 2
	var sawRange string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawRange = r.Header.Get("Range")
		if sawRange != fmt.Sprintf("bytes=%d-", half) {
			t.Errorf("Range = %q, want bytes=%d-", sawRange, half)
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", half, len(full)-1, len(full)))
		w.Header().Set("Content-Length", fmt.Sprint(len(full)-half))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(full[half:])
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "GitReport.exe")
	if err := os.WriteFile(dest+".part", full[:half], 0o644); err != nil {
		t.Fatalf("预置 .part：%v", err)
	}
	c := &Client{}
	if err := c.DownloadFromSources(context.Background(), []Source{{Name: "续传", URL: srv.URL}}, dest, ""); err != nil {
		t.Fatalf("续传应成功：%v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取结果：%v", err)
	}
	if string(got) != string(full) {
		t.Fatalf("续传结果长度 %d，want %d", len(got), len(full))
	}
}

// 哈希对不上说明内容被改过或下坏了，必须拒绝。
func TestDownloadRejectsBadDigest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "GitReport.exe")
	c := &Client{}
	err := c.DownloadFromSources(context.Background(), []Source{{Name: "x", URL: srv.URL}}, dest, "sha256:"+strings.Repeat("00", 32))
	if err == nil {
		t.Fatal("哈希不匹配时必须报错")
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Fatal("哈希不匹配时不应留下目标文件")
	}
}

// 哈希正确时正常放行。
func TestDownloadAcceptsGoodDigest(t *testing.T) {
	body := []byte("good-payload")
	sum := sha256.Sum256(body)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "GitReport.exe")
	c := &Client{}
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if err := c.DownloadFromSources(context.Background(), []Source{{Name: "x", URL: srv.URL}}, dest, digest); err != nil {
		t.Fatalf("哈希正确时应成功：%v", err)
	}
}

// 全挂了要把每个入口的名字和原因都带出来，用户才知道试过什么。
func TestDownloadAllSourcesFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()

	c := &Client{}
	err := c.DownloadFromSources(context.Background(), []Source{
		{Name: "API 端点 + 代理", URL: srv.URL},
		{Name: "网页地址 + 直连", URL: srv.URL, Direct: true},
	}, filepath.Join(t.TempDir(), "x.exe"), "")
	if err == nil {
		t.Fatal("全部入口失败时必须报错")
	}
	for _, want := range []string{"API 端点 + 代理", "网页地址 + 直连"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误信息应包含入口名 %q，实际：%v", want, err)
		}
	}
}

// .part 比远端还长（上次其实下完了没改名）时服务器会回 416，此时应丢掉重下而不是卡死。
func TestDownloadRetriesWhenRangeRejected(t *testing.T) {
	body := []byte("payload-after-416")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "GitReport.exe")
	if err := os.WriteFile(dest+".part", make([]byte, 1024), 0o644); err != nil {
		t.Fatalf("预置 .part：%v", err)
	}
	c := &Client{}
	if err := c.DownloadFromSources(context.Background(), []Source{{Name: "416", URL: srv.URL}}, dest, ""); err != nil {
		t.Fatalf("416 后应重下成功：%v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取结果：%v", err)
	}
	if string(got) != string(body) {
		t.Fatalf("内容 = %q, want %q", got, body)
	}
}

// 入口顺序固定：API 域名优先（网页域名更容易被拦），每个域名先代理后直连。
func TestInfoSourcesOrder(t *testing.T) {
	info := Info{AssetAPIURL: "https://api.example/a", DownloadURL: "https://web.example/a"}
	got := info.Sources()
	want := []struct {
		name   string
		direct bool
	}{
		{"API 端点 + 代理", false},
		{"API 端点 + 直连", true},
		{"网页地址 + 代理", false},
		{"网页地址 + 直连", true},
	}
	if len(got) != len(want) {
		t.Fatalf("入口数 = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Name != want[i].name || got[i].Direct != want[i].direct {
			t.Fatalf("第 %d 个入口 = {%q, direct=%v}, want {%q, direct=%v}",
				i, got[i].Name, got[i].Direct, want[i].name, want[i].direct)
		}
	}

	// 老 release 没有 API 地址时，只剩网页地址的两个入口
	only := Info{DownloadURL: "https://web.example/a"}
	if n := len(only.Sources()); n != 2 {
		t.Fatalf("只有网页地址时入口数 = %d, want 2", n)
	}
}

// Check 要把 API 资产端点与 digest 一并带出来，下载时才能用。
func TestCheckExposesAssetAPIURL(t *testing.T) {
	body := `[{"tag_name":"app-v0.3.0","body":"x","assets":[
	  {"name":"GitReport.exe","browser_download_url":"https://github.com/o/r/releases/download/app-v0.3.0/GitReport.exe",
	   "url":"https://api.github.com/repos/o/r/releases/assets/42","digest":"sha256:abc"}
	]}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	info, err := c.Check(context.Background(), "o", "r", "0.2.0")
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if info.AssetAPIURL != "https://api.github.com/repos/o/r/releases/assets/42" {
		t.Fatalf("AssetAPIURL = %q", info.AssetAPIURL)
	}
	if info.Digest != "sha256:abc" {
		t.Fatalf("Digest = %q", info.Digest)
	}
}
