package prompt

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/llm"
)

// DefaultStyle 是随程序内置的默认风格；首次启动时会被写到数据目录，之后以磁盘那份为准。
//
//go:embed style.md
var DefaultStyle string

// Input 是拼提示词需要的全部材料；风格与偏好都由调用方从磁盘读好后传进来。
type Input struct {
	Kind        collect.Kind
	Range       collect.DateRange
	RepoName    string
	Style       string
	Preferences string
	Commits     []collect.Commit
	// Worktree 是未提交改动的文件清单，形如 " M app/main.go"；是否采集由设置里的开关决定。
	Worktree []string
}

const (
	// maxTotalChars 控制整个提交清单的字符上限，超了按时间倒序砍最早的。
	maxTotalChars = 60000
	// maxCommitMsg 控制单条提交的字符上限，防止一条巨型提交吃掉预算。
	maxCommitMsg = 800
)

// Build 生成 system + user 两条消息；system 里放风格文件全文与用户偏好。
// 风格完全由外部传入，传空时回落到内置默认风格，代码里不再写死任何措辞。
func Build(in Input) []llm.Message {
	style := strings.TrimSpace(in.Style)
	if style == "" {
		style = strings.TrimSpace(DefaultStyle)
	}

	var sys strings.Builder
	sys.WriteString(style)
	sys.WriteString("\n")
	if p := strings.TrimSpace(in.Preferences); p != "" {
		sys.WriteString("\n## 用户长期偏好（优先级高于上面的风格规则）\n")
		sys.WriteString(p)
		sys.WriteString("\n")
	}

	var usr strings.Builder
	label := "日报"
	if in.Kind == collect.KindWeekly {
		label = "周报"
	}
	fmt.Fprintf(&usr, "仓库：%s\n类型：%s\n区间：%s 至 %s\n\n",
		in.RepoName, label,
		in.Range.Start.Format("2006-01-02"), in.Range.End.Format("2006-01-02"))

	switch {
	case len(in.Commits) > 0:
		usr.WriteString("提交记录（新到旧）：\n")
		text, _ := SummarizeCommits(in.Commits)
		usr.WriteString(text)
	case len(in.Worktree) > 0:
		// 没有提交但有未提交改动时，直接把这些文件交给模型，不用再让它凭空补。
		usr.WriteString("本期没有提交，以下文件有未提交的改动：\n")
		for _, line := range in.Worktree {
			usr.WriteString(line)
			usr.WriteString("\n")
		}
		usr.WriteString("\n请根据这些改动写出实际做了什么，不要编造改动之外的内容。\n")
	default:
		// 提交和改动都没有时只输出标题，宁可空着也不编造。
		usr.WriteString("本期没有提交记录，也没有未提交的改动。只输出标题，不要编造任何工作内容。\n")
	}

	return []llm.Message{
		{Role: "system", Content: sys.String()},
		{Role: "user", Content: usr.String()},
	}
}

// SummarizeCommits 把提交拼成文本，按时间倒序保留，超预算的丢弃并返回条数。
func SummarizeCommits(commits []collect.Commit) (string, int) {
	var b strings.Builder
	total := 0
	kept := 0
	for i := len(commits) - 1; i >= 0; i-- {
		c := commits[i]
		line := fmt.Sprintf("%s %s\n%s\n",
			c.TimeStr, c.Hash, cut(c.Subject, c.Body))
		n := len([]rune(line))
		if total+n > maxTotalChars {
			omitted := len(commits) - kept
			fmt.Fprintf(&b, "\n（更早的 %d 条提交因长度限制省略）\n", omitted)
			return b.String(), omitted
		}
		b.WriteString(line)
		total += n
		kept++
	}
	return b.String(), 0
}

// cut 把单条提交的主题与正文控制在 maxCommitMsg 字以内。
func cut(subject, body string) string {
	text := subject
	if strings.TrimSpace(body) != "" {
		text = subject + "\n" + body
	}
	r := []rune(text)
	if len(r) <= maxCommitMsg {
		return text
	}
	return string(r[:maxCommitMsg]) + "…"
}

/**
 * @brief 规整模型输出
 * @param text 模型返回的正文
 * @return 去掉空行与行尾空白后的正文
 * @note 模型偶尔会在「1、xxx」之间插空行，风格文件要求行与行连续，落盘前统一压掉
 */
func Normalize(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	return strings.Join(out, "\n")
}
