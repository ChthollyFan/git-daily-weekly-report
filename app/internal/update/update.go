package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// RepoOwner 与 RepoName 是本应用发布更新的仓库，检查更新时固定访问它们。
const (
	RepoOwner = "ChthollyFan"
	RepoName  = "git-daily-weekly-report"

	// assetName 是 Release 里应用二进制的固定名字，缺了就跳过该版本
	assetName = "GitReport.exe"
	// tagPrefix 把应用版本与仓库里的技能版本区分开，技能打 v1.5.0，应用打 app-v0.2.0
	tagPrefix = "app-v"
)

// Info 是检查更新的结果，字段直接给界面用。
type Info struct {
	Current     string `json:"current"`
	Latest      string `json:"latest"`
	HasUpdate   bool   `json:"hasUpdate"`
	Notes       string `json:"notes"`
	DownloadURL string `json:"downloadUrl"`
}

// Client 负责访问 GitHub Release，BaseURL、HTTPClient 与 Proxy 可替换以便测试。
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	// Proxy 是检查更新与下载时使用的代理，nil 表示直连
	Proxy *url.URL
	// OnProgress 非空时在下载过程中回调已下载与总字节数，供界面显示进度；
	// 只在下载协程内调用，调用方自行决定如何转发。
	OnProgress func(done, total int64)
}

// newHTTPClient 按 Client 的代理与超时构造 http.Client。
// Go 自带的 http.ProxyFromEnvironment 不读 Windows 系统代理，代理地址统一由调用方解析后传进来。
// timeout 为 0 表示不设总超时，交给各阶段超时与调用方 context 兜底。
func (c *Client) newHTTPClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyURL(c.Proxy),
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

// checkHTTPClient 返回检查更新用的客户端：响应只是一小段 JSON，20 秒总超时足够。
// HTTPClient 非空时优先用它，测试与既有调用方依赖这个注入点。
func (c *Client) checkHTTPClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return c.newHTTPClient(20 * time.Second)
}

// NewClient 返回默认指向 GitHub 官方 API 的客户端。
func NewClient() *Client {
	return &Client{BaseURL: "https://api.github.com"}
}

// release 只解析用得到的字段，其余交给 encoding/json 忽略。
type release struct {
	TagName string `json:"tag_name"`
	Body    string `json:"body"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

/**
 * @brief 查询仓库里版本最高的应用 Release 并与当前版本比较
 * @param ctx 请求上下文，用于取消
 * @param owner 仓库所有者
 * @param repo 仓库名
 * @param current 当前应用版本，形如 0.1.0
 * @return 检查结果；仓库里还没有任何应用 Release 时返回 Latest 为空且 HasUpdate 为假
 * @note 只认 app-v 前缀且带 GitReport.exe 资产的 Release，技能版本的 tag 会被忽略
 */
func (c *Client) Check(ctx context.Context, owner, repo, current string) (Info, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=30", strings.TrimRight(c.BaseURL, "/"), owner, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Info{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := c.checkHTTPClient().Do(req)
	if err != nil {
		return Info{}, fmt.Errorf("无法连接更新服务器：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return Info{}, fmt.Errorf("更新服务器返回 HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	var list []release
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return Info{}, fmt.Errorf("无法解析更新信息：%w", err)
	}

	info := Info{Current: current}
	var bestVer, bestURL, bestNotes string
	for _, r := range list {
		if !strings.HasPrefix(r.TagName, tagPrefix) {
			continue
		}
		ver := strings.TrimPrefix(r.TagName, tagPrefix)
		dl := ""
		for _, a := range r.Assets {
			if a.Name == assetName {
				dl = a.URL
				break
			}
		}
		if dl == "" {
			continue
		}
		if bestVer == "" || compareVersion(ver, bestVer) > 0 {
			bestVer, bestURL, bestNotes = ver, dl, r.Body
		}
	}
	if bestVer == "" {
		return info, nil
	}

	info.Latest = bestVer
	info.Notes = bestNotes
	info.DownloadURL = bestURL
	info.HasUpdate = compareVersion(bestVer, current) > 0
	return info, nil
}

/**
 * @brief 把新版本下载到指定路径
 * @param ctx 请求上下文
 * @param url Release 资产地址
 * @param dest 落地文件路径，父目录必须已存在
 * @return 下载或写入失败时返回错误
 * @note 安装包十几 MB，慢速网络下不能设总超时；先写 .part 再改名，失败不留半截文件
 */
func (c *Client) Download(ctx context.Context, url, dest string) error {
	// 30 分钟兜底，正常下载远用不到，只防止极端卡死时永远挂着
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	// 下载用独立客户端：不设总超时，安装包十几 MB，慢速网络下会被总超时掐断
	resp, err := c.newHTTPClient(0).Do(req)
	if err != nil {
		return fmt.Errorf("下载失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}

	part := dest + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	// 失败时先关文件再删，Windows 下打开中的文件删不掉
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(part)
		}
	}()

	total := resp.ContentLength
	var done int64
	var lastEmit time.Time
	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err = f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			// 200ms 节流，避免小分块时把事件刷爆
			if c.OnProgress != nil && time.Since(lastEmit) >= 200*time.Millisecond {
				lastEmit = time.Now()
				c.OnProgress(done, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			err = readErr
			return err
		}
	}
	if c.OnProgress != nil {
		c.OnProgress(done, total)
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(part, dest)
}

/**
 * @brief 生成替换脚本并结束当前进程，脚本会在进程退出后覆盖 exe 并重启
 * @param newExe 已下载好的新版本路径
 * @return 写脚本失败时返回错误；成功时函数不返回，直接 os.Exit(0)
 * @note Windows 不允许覆盖正在运行的 exe，只能交给外部批处理在退出后动手
 */
func ApplyAndRestart(newExe string) error {
	oldExe, err := os.Executable()
	if err != nil {
		return err
	}
	scriptPath := newExe + ".install.bat"
	// 等待旧进程退出、最多重试两次覆盖，最后启动新版本并自删
	script := fmt.Sprintf(`@echo off
ping 127.0.0.1 -n 4 >nul
taskkill /f /im "%%~nx2" >nul 2>&1
copy /y "%%~1" "%%~2" >nul 2>&1
if errorlevel 1 (
  ping 127.0.0.1 -n 3 >nul
  copy /y "%%~1" "%%~2" >nul 2>&1
)
start "" "%%~2"
del "%%~f0"
`)
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		return err
	}
	return startInstaller(scriptPath, newExe, oldExe)
}

// compareVersion 按点分数字比较版本，任何非数字后缀都被忽略。
func compareVersion(a, b string) int {
	pa, pb := parseVersion(a), parseVersion(b)
	for i := 0; i < 3; i++ {
		switch {
		case pa[i] > pb[i]:
			return 1
		case pa[i] < pb[i]:
			return -1
		}
	}
	return 0
}

// parseVersion 把 0.10.2 拆成三段数字，缺位补零。
func parseVersion(v string) [3]int {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.Split(v, ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(strings.SplitN(parts[i], "-", 2)[0])
		out[i] = n
	}
	return out
}
