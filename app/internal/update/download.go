package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// Source 是同一个安装包的某一种取法；依次失败依次换下一种。
type Source struct {
	Name   string            // 展示给用户看的入口名，失败时进清单
	URL    string            // 实际请求地址
	Header map[string]string // 额外的请求头，API 资产端点需要 Accept: application/octet-stream
	Direct bool              // true 表示不走代理直连
}

// downloadHTTPClient 是下载专用客户端：不设总超时，只用 8 秒响应头超时快速识别打不通的入口。
func (c *Client) downloadHTTPClient(direct bool) *http.Client {
	proxy := c.Proxy
	if direct {
		proxy = nil
	}
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyURL(proxy),
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}}
}

// apiAcceptHeader 让 API 资产端点返回文件本体而不是 JSON 元信息。
var apiAcceptHeader = map[string]string{"Accept": "application/octet-stream"}

// Sources 按优先级列出该安装包的下载入口，覆盖「API 域名 / 网页域名 × 代理 / 直连」四种组合。
// GitHub 网页域名在国内常被拦，API 域名通常还通，所以 API 端点排前面先试。
func (i Info) Sources() []Source {
	var out []Source
	if i.AssetAPIURL != "" {
		out = append(out,
			Source{Name: "API 端点 + 代理", URL: i.AssetAPIURL, Header: apiAcceptHeader},
			Source{Name: "API 端点 + 直连", URL: i.AssetAPIURL, Header: apiAcceptHeader, Direct: true},
		)
	}
	if i.DownloadURL != "" {
		out = append(out,
			Source{Name: "网页地址 + 代理", URL: i.DownloadURL},
			Source{Name: "网页地址 + 直连", URL: i.DownloadURL, Direct: true},
		)
	}
	return out
}

// errRangeNotSatisfiable 表示 .part 已经比远端还长（多半是上次下完没改名），需要整份重下。
var errRangeNotSatisfiable = errors.New("服务器拒绝续传范围")

/**
 * @brief 依次尝试各下载入口，任意一个下完并通过校验就返回
 * @param ctx 用于取消的上下文，内部再叠加 30 分钟兜底
 * @param sources 候选入口，按优先级排列
 * @param dest 最终文件路径，下载过程中写入 dest+".part"
 * @param digest 期望的 sha256，形如 sha256:xxx；为空则跳过校验
 * @return 全部入口失败时返回带逐条原因的汇总错误
 * @note 失败时保留 .part 以便下次续传；校验不通过则丢弃，避免坏数据被续传
 */
func (c *Client) DownloadFromSources(ctx context.Context, sources []Source, dest, digest string) error {
	if len(sources) == 0 {
		return fmt.Errorf("没有可用的下载入口")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	part := dest + ".part"
	var failures []string
	for _, src := range sources {
		err := c.fetchToPart(ctx, src, part)
		// 416 说明 .part 比远端还长，丢掉重下一次，否则这个入口永远过不去
		if errors.Is(err, errRangeNotSatisfiable) {
			_ = os.Remove(part)
			err = c.fetchToPart(ctx, src, part)
		}
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s：%v", src.Name, err))
			continue
		}
		if digest != "" {
			if err := verifySHA256(part, digest); err != nil {
				failures = append(failures, fmt.Sprintf("%s：%v", src.Name, err))
				_ = os.Remove(part)
				continue
			}
		}
		if err := os.Rename(part, dest); err != nil {
			return fmt.Errorf("保存下载文件失败：%w", err)
		}
		return nil
	}
	return fmt.Errorf("所有下载入口都失败：\n%s", strings.Join(failures, "\n"))
}

// fetchToPart 把入口内容写入 part；本地已有 part 时用 Range 请求续传，服务器不支持则从头来。
func (c *Client) fetchToPart(ctx context.Context, src Source, part string) error {
	var offset int64
	if st, err := os.Stat(part); err == nil {
		offset = st.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return err
	}
	for k, v := range src.Header {
		req.Header.Set(k, v)
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	resp, err := c.downloadHTTPClient(src.Direct).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var flag int
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flag = os.O_WRONLY | os.O_APPEND
	case http.StatusOK:
		// 服务器不认 Range，只能整份重下
		offset = 0
		flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	case http.StatusRequestedRangeNotSatisfiable:
		return errRangeNotSatisfiable
	default:
		return fmt.Errorf("HTTP %s", resp.Status)
	}

	f, err := os.OpenFile(part, flag, 0o644)
	if err != nil {
		return err
	}

	total := resp.ContentLength
	if total > 0 {
		total += offset
	}
	done := offset
	lastReport := time.Now()
	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := f.Write(buf[:n]); writeErr != nil {
				_ = f.Close()
				return writeErr
			}
			done += int64(n)
			if c.OnProgress != nil && time.Since(lastReport) >= 200*time.Millisecond {
				lastReport = time.Now()
				c.OnProgress(done, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			return readErr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if c.OnProgress != nil {
		c.OnProgress(done, total)
	}
	return nil
}

// verifySHA256 比对文件哈希；want 兼容带 sha256: 前缀与纯十六进制两种写法。
func verifySHA256(path, want string) error {
	want = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(want)), "sha256:")
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("下载内容校验失败（sha256 不匹配）")
	}
	return nil
}
