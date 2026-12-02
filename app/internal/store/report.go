package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Report 是一份已生成的报告，正文与元数据一起存在 front matter 里。
type Report struct {
	Date        string `json:"date"`
	Kind        string `json:"kind"`
	CardID      string `json:"cardId"`
	Repo        string `json:"repo"`
	Branch      string `json:"branch"`
	Model       string `json:"model"`
	TokensIn    int    `json:"tokensIn"`
	TokensOut   int    `json:"tokensOut"`
	ElapsedMS   int    `json:"elapsedMs"`
	GeneratedAt string `json:"generatedAt"`
	Body        string `json:"body"`
}

// reportsRoot 是报告总目录，位于数据目录的同级。
func (s *Store) reportsRoot() string {
	return filepath.Join(filepath.Dir(s.root), "reports")
}

// ReportPath 给出某张卡某天的报告路径。
func (s *Store) ReportPath(reportDir, date, kind string) string {
	return filepath.Join(s.reportsRoot(), reportDir, fmt.Sprintf("%s-%s.md", date, kind))
}

// WriteReport 原子写入报告：先写 .tmp 再改名，失败时旧文件保持原样。
func (s *Store) WriteReport(reportDir string, r Report) (string, error) {
	path := s.ReportPath(reportDir, r.Date, r.Kind)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "date: %s\n", r.Date)
	fmt.Fprintf(&b, "kind: %s\n", r.Kind)
	fmt.Fprintf(&b, "cardId: %s\n", r.CardID)
	fmt.Fprintf(&b, "repo: %s\n", r.Repo)
	fmt.Fprintf(&b, "branch: %s\n", r.Branch)
	fmt.Fprintf(&b, "model: %s\n", r.Model)
	fmt.Fprintf(&b, "tokensIn: %d\n", r.TokensIn)
	fmt.Fprintf(&b, "tokensOut: %d\n", r.TokensOut)
	fmt.Fprintf(&b, "elapsedMs: %d\n", r.ElapsedMS)
	fmt.Fprintf(&b, "generatedAt: %s\n", r.GeneratedAt)
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(r.Body))
	b.WriteString("\n")

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// ReadReport 解析一份报告文件。
func ReadReport(path string) (Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Report{}, err
	}
	return parseReport(string(data)), nil
}

// parseReport 手工解析单层 front matter，正文里出现的 --- 不受影响。
func parseReport(content string) Report {
	r := Report{}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		r.Body = strings.TrimSpace(content)
		return r
	}
	rest := content[len("---\n"):]
	// 只在 front matter 段内找结束标记，正文里的分隔线不会被误当作结尾。
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		r.Body = strings.TrimSpace(content)
		return r
	}
	head := rest[:end]
	r.Body = strings.TrimSpace(rest[end+len("\n---\n"):])

	for _, line := range strings.Split(head, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "date":
			r.Date = value
		case "kind":
			r.Kind = value
		case "cardId":
			r.CardID = value
		case "repo":
			r.Repo = value
		case "branch":
			r.Branch = value
		case "model":
			r.Model = value
		case "generatedAt":
			r.GeneratedAt = value
		case "tokensIn":
			r.TokensIn, _ = strconv.Atoi(value)
		case "tokensOut":
			r.TokensOut, _ = strconv.Atoi(value)
		case "elapsedMs":
			r.ElapsedMS, _ = strconv.Atoi(value)
		}
	}
	return r
}

// ListReports 列出某张卡的全部报告，按日期倒序。目录不存在返回空列表。
func (s *Store) ListReports(reportDir string) ([]Report, error) {
	dir := filepath.Join(s.reportsRoot(), reportDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []Report{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Report
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		r, err := ReadReport(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date > out[j].Date
		}
		return out[i].Kind < out[j].Kind
	})
	return out, nil
}
