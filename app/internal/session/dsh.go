package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
)

const (
	// DSHID 是 DeepSeek Harness 来源的稳定标识。
	DSHID = "dsh"

	dshName    = "DeepSeek Harness"
	dshSummary = "读取与当前仓库关联的 DeepSeek Harness 会话正文"

	sessionFileName = "session.v4.jsonl.zstd"

	dshMaxRetries = 3
	dshRetryDelay = 150 * time.Millisecond
)

// DSH 是 DeepSeek Harness 会话来源，读取 $DSH_HOME/sessions 下的 v4 zstd 会话日志。
type DSH struct {
	home       string
	resolveErr error
	maxRetries int
	retryDelay time.Duration
}

// NewDSHSource 解析 DSH_HOME 并构造来源；解析失败留到 Status/Collect 上报。
func NewDSHSource() *DSH {
	home, err := resolveDSHHome()
	return &DSH{
		home:       home,
		resolveErr: err,
		maxRetries: dshMaxRetries,
		retryDelay: dshRetryDelay,
	}
}

// ID 返回来源标识。
func (d *DSH) ID() string { return DSHID }

// Name 返回来源显示名。
func (d *DSH) Name() string { return dshName }

// Summary 返回来源说明。
func (d *DSH) Summary() string { return dshSummary }

// DefaultEnabled 表示启用插件后 DSH 来源默认打开。
func (d *DSH) DefaultEnabled() bool { return true }

// sessionsRoot 返回解析后的 sessions 根目录。
func (d *DSH) sessionsRoot() string {
	if d.home == "" {
		return ""
	}
	return filepath.Join(d.home, "sessions")
}

// Status 实时探测 sessions 根目录是否存在且可读。
func (d *DSH) Status() Status {
	root := d.sessionsRoot()
	if d.resolveErr != nil {
		return Status{Path: root, Available: false, Reason: "无法解析会话目录: " + d.resolveErr.Error()}
	}
	info, err := os.Stat(root)
	if err != nil {
		reason := "无法访问会话目录: " + err.Error()
		if os.IsNotExist(err) {
			reason = "会话目录不存在"
		}
		return Status{Path: root, Available: false, Reason: reason}
	}
	if !info.IsDir() {
		return Status{Path: root, Available: false, Reason: "会话路径不是目录"}
	}
	if _, err := os.ReadDir(root); err != nil {
		return Status{Path: root, Available: false, Reason: "无法读取会话目录: " + err.Error()}
	}
	return Status{Path: root, Available: true}
}

// Collect 扫描工作区对应的 DSH 项目目录，返回日期范围内的会话正文与失败项。
func (d *DSH) Collect(ctx context.Context, repoPath string, dates collect.DateRange) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(repoPath) == "" {
		return Result{}, errors.New("仓库路径不能为空")
	}
	cwd, err := normalizeCwd(repoPath)
	if err != nil {
		return Result{}, fmt.Errorf("解析仓库路径失败: %w", err)
	}
	key, err := projectKey(cwd)
	if err != nil {
		return Result{}, err
	}

	var res Result
	if d.resolveErr != nil {
		res.Failures = append(res.Failures, Failure{Reason: "无法解析会话目录: " + d.resolveErr.Error()})
		return res, nil
	}
	root := d.sessionsRoot()
	info, err := os.Stat(root)
	if err != nil {
		reason := "无法访问会话目录: " + err.Error()
		if os.IsNotExist(err) {
			reason = "会话目录不存在"
		}
		res.Failures = append(res.Failures, Failure{Path: root, Reason: reason})
		return res, nil
	}
	if !info.IsDir() {
		res.Failures = append(res.Failures, Failure{Path: root, Reason: "会话路径不是目录"})
		return res, nil
	}

	projectDir := filepath.Join(root, key)
	entries, err := os.ReadDir(projectDir)
	if err != nil {
		// sessions 根存在但工作区目录不存在或范围内没有会话，属于正常空结果。
		if os.IsNotExist(err) {
			return res, nil
		}
		res.Failures = append(res.Failures, Failure{Path: projectDir, Reason: "无法读取工作区会话目录: " + err.Error()})
		return res, nil
	}

	loc := dates.Start.Location()
	startDay := time.Date(dates.Start.Year(), dates.Start.Month(), dates.Start.Day(), 0, 0, 0, 0, loc)
	endDay := time.Date(dates.End.Year(), dates.End.Month(), dates.End.Day(), 0, 0, 0, 0, dates.End.Location())
	nextDay := time.Date(endDay.Year(), endDay.Month(), endDay.Day()+1, 0, 0, 0, 0, endDay.Location())
	startMs := startDay.UnixMilli()
	endMs := nextDay.UnixMilli()

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if !entry.IsDir() {
			continue
		}
		dirName := entry.Name()
		filePath := filepath.Join(projectDir, dirName, sessionFileName)
		if fileInfo, err := os.Stat(filePath); err != nil {
			reason := "无法访问会话文件: " + err.Error()
			if os.IsNotExist(err) {
				reason = "未找到 session.v4.jsonl.zstd（只支持 v4 zstd 格式）"
			}
			res.Failures = append(res.Failures, Failure{SessionID: dirName, Path: filePath, Reason: reason})
			continue
		} else if fileInfo.IsDir() {
			res.Failures = append(res.Failures, Failure{SessionID: dirName, Path: filePath, Reason: "会话文件不是普通文件"})
			continue
		}

		plain, err := d.loadSessionPlaintext(ctx, filePath)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Result{}, ctxErr
			}
			res.Failures = append(res.Failures, Failure{SessionID: dirName, Path: filePath, Reason: err.Error()})
			continue
		}

		header, events, skip, err := parseSessionLog(plain, cwd)
		if err != nil {
			sessionID := header.ID
			if sessionID == "" {
				sessionID = dirName
			}
			res.Failures = append(res.Failures, Failure{SessionID: sessionID, Path: filePath, Reason: err.Error()})
			continue
		}
		if skip {
			continue
		}

		nodes, err := foldSurface(events[ownStart(events):])
		if err != nil {
			res.Failures = append(res.Failures, Failure{SessionID: header.ID, Path: filePath, Reason: err.Error()})
			continue
		}
		sess, ok := buildSession(header.ID, nodes, startMs, endMs, loc)
		if !ok {
			continue
		}
		res.Sessions = append(res.Sessions, sess)
	}

	sort.SliceStable(res.Sessions, func(i, j int) bool {
		if !res.Sessions[i].Start.Equal(res.Sessions[j].Start) {
			return res.Sessions[i].Start.Before(res.Sessions[j].Start)
		}
		return res.Sessions[i].ID < res.Sessions[j].ID
	})
	return res, nil
}

// resolveDSHHome 按 DSH 规则解析会话数据根目录：DSH_HOME 非空白优先，否则 ~/.dsh。
func resolveDSHHome() (string, error) {
	home, homeErr := os.UserHomeDir()
	raw := os.Getenv("DSH_HOME")
	selected := raw
	if strings.TrimSpace(selected) == "" {
		if homeErr != nil {
			return "", fmt.Errorf("无法确定用户主目录: %w", homeErr)
		}
		selected = filepath.Join(home, ".dsh")
	}
	if selected == "~" || strings.HasPrefix(selected, "~/") || strings.HasPrefix(selected, `~\`) {
		if homeErr != nil {
			return "", fmt.Errorf("无法确定用户主目录: %w", homeErr)
		}
		if selected == "~" {
			selected = home
		} else {
			selected = filepath.Join(home, selected[2:])
		}
	}
	abs, err := filepath.Abs(selected)
	if err != nil {
		return "", fmt.Errorf("解析 DSH_HOME 失败: %w", err)
	}
	return abs, nil
}

// normalizeCwd 把仓库路径规范化为绝对路径，与 DSH header.cwd 的比较口径保持一致。
func normalizeCwd(repoPath string) (string, error) {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// projectKey 按 DSH 的转义规则把工作区绝对路径映射为项目目录名。
// 分隔符连串折叠为单个 '-'；其余字符只保留 [A-Za-z0-9._-]，其他 UTF-16 码元写成 ~XXXX。
func projectKey(cwd string) (string, error) {
	if cwd == "" {
		return "", errors.New("工作区路径为空，无法定位会话目录")
	}
	units := utf16.Encode([]rune(cwd))
	var b strings.Builder
	separatorRun := false
	for _, code := range units {
		switch {
		case code == '/' || code == '\\' || code == ':':
			if !separatorRun {
				b.WriteByte('-')
			}
			separatorRun = true
		case code != '~' && isSafePathCode(code):
			b.WriteRune(rune(code))
			separatorRun = false
		default:
			fmt.Fprintf(&b, "~%04X", code)
			separatorRun = false
		}
	}
	slug := strings.TrimLeft(b.String(), "-")
	if slug == "" {
		slug = "root"
	}
	if len(slug) > 251 {
		slug = slug[:251]
	}
	return "--" + slug + "--", nil
}

// isSafePathCode 判断码元是否属于 DSH 项目目录允许原样保留的字符集。
func isSafePathCode(code uint16) bool {
	return (code >= 'A' && code <= 'Z') ||
		(code >= 'a' && code <= 'z') ||
		(code >= '0' && code <= '9') ||
		code == '.' || code == '_' || code == '-'
}
