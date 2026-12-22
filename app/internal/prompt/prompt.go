package prompt

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/llm"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/session"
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
	// Sessions 是当天与仓库关联的 agent 工具会话正文；为空时提示词保持原有样子。
	Sessions []session.Session
}

const (
	// maxTotalChars 控制整个提交清单的字符上限，超了按时间倒序砍最早的。
	maxTotalChars = 60000
	// maxCommitMsg 控制单条提交的字符上限，防止一条巨型提交吃掉预算。
	maxCommitMsg = 800
	// maxSessionChars 控制单个会话的字符上限，超了保留最新消息。
	maxSessionChars = 8000
	// maxMessageChars 控制单条消息正文的字符上限，超了保留开头。
	maxMessageChars = 2000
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

	// gitText 记录 Git 素材实际写入提示词的文本，用来按同一口径扣减会话预算。
	var gitText strings.Builder
	switch {
	case len(in.Commits) > 0:
		usr.WriteString("提交记录（新到旧）：\n")
		text, _ := SummarizeCommits(in.Commits)
		usr.WriteString(text)
		gitText.WriteString(text)
	case len(in.Worktree) > 0:
		// 没有提交但有未提交改动时，直接把这些文件交给模型，不用再让它凭空补。
		usr.WriteString("本期没有提交，以下文件有未提交的改动：\n")
		for _, line := range in.Worktree {
			usr.WriteString(line)
			usr.WriteString("\n")
			gitText.WriteString(line)
			gitText.WriteString("\n")
		}
		usr.WriteString("\n请根据这些改动写出实际做了什么，不要编造改动之外的内容。\n")
	case len(in.Sessions) > 0:
		// 有会话正文时不再走「只输出标题」的兜底，下面会追加会话段。
	default:
		// 提交和改动都没有时只输出标题，宁可空着也不编造。
		usr.WriteString("本期没有提交记录，也没有未提交的改动。只输出标题，不要编造任何工作内容。\n")
	}
	if len(in.Sessions) > 0 {
		if section := renderSessions(in.Sessions, len([]rune(gitText.String()))); section != "" {
			if gitText.Len() > 0 {
				usr.WriteString("\n")
			}
			usr.WriteString(section)
		}
	}

	return []llm.Message{
		{Role: "system", Content: sys.String()},
		{Role: "user", Content: usr.String()},
	}
}

// sessionLine 是已准备好的一条会话消息行：role 前缀加截断后的正文。
type sessionLine struct {
	text string
	rune int
}

// preparedSession 是一个有正文的会话及其按时间正序的消息行。
type preparedSession struct {
	session session.Session
	lines   []sessionLine
}

// keptSession 是最终保留在提示词里的一个会话。
type keptSession struct {
	session session.Session
	body    string
	omitted int
}

// renderSessions 把会话素材渲染成提示词段落，严格按剩余预算保留最新会话与最新消息。
// 预算只计会话标题、消息与必要空行，省略说明行不占预算。
func renderSessions(sessions []session.Session, gitChars int) string {
	prepared := prepareSessions(sessions)
	if len(prepared) == 0 {
		return ""
	}
	sort.SliceStable(prepared, func(i, j int) bool {
		if !prepared[i].session.Start.Equal(prepared[j].session.Start) {
			return prepared[i].session.Start.Before(prepared[j].session.Start)
		}
		return prepared[i].session.ID < prepared[j].session.ID
	})

	// 会话可用额度是总预算减去 Git 素材实际占用的字符，顺带把负数和异常大的值夹回合理范围。
	budget := maxTotalChars - gitChars
	if budget > maxTotalChars {
		budget = maxTotalChars
	}
	if budget < 0 {
		budget = 0
	}
	const heading = "会话记录：\n"
	headingRunes := len([]rune(heading))
	if budget < headingRunes {
		return fmt.Sprintf("（更早的 %d 个会话因长度限制省略）\n", len(prepared))
	}

	// 从最新会话、最新消息往前保留；编号先按全部会话的位数估算，保证标题长度不会低估。
	remaining := budget
	kept := make([]keptSession, 0, len(prepared))
	for i := len(prepared) - 1; i >= 0; i-- {
		ps := prepared[i]
		headerRunes := len([]rune(formatSessionHeader(ps.session, len(prepared))))
		last := ps.lines[len(ps.lines)-1]
		base := headerRunes + 1 + last.rune + 1
		if len(kept) > 0 {
			base++ // 会话之间的空行
		} else {
			base += headingRunes
		}
		if base > remaining {
			break
		}

		// 单会话上限按标题加消息本体计算，不含段落标题与会话间空行。
		sessionUsed := headerRunes + 1 + last.rune + 1
		used := base
		selected := []sessionLine{last}
		for j := len(ps.lines) - 2; j >= 0; j-- {
			line := ps.lines[j]
			cost := line.rune + 2 // 前一条消息与空行
			if sessionUsed+cost > maxSessionChars || used+cost > remaining {
				break
			}
			selected = append(selected, line)
			sessionUsed += cost
			used += cost
		}

		var b strings.Builder
		for k := len(selected) - 1; k >= 0; k-- {
			b.WriteString(selected[k].text)
			if k > 0 {
				b.WriteString("\n\n")
			}
		}
		omitted := len(ps.lines) - len(selected)
		kept = append(kept, keptSession{session: ps.session, body: b.String(), omitted: omitted})
		remaining -= used
	}

	totalOmitted := len(prepared) - len(kept)
	var out strings.Builder
	out.WriteString(heading)
	if totalOmitted > 0 {
		fmt.Fprintf(&out, "（更早的 %d 个会话因长度限制省略）\n", totalOmitted)
	}
	// kept 是从新到旧收集的，倒序输出后按时间从早到晚编号 1..K。
	for k := len(kept) - 1; k >= 0; k-- {
		if k < len(kept)-1 {
			out.WriteString("\n")
		}
		entry := kept[k]
		number := len(kept) - k
		out.WriteString(formatSessionHeader(entry.session, number))
		out.WriteString("\n")
		if entry.omitted > 0 {
			fmt.Fprintf(&out, "（该会话更早的 %d 条消息因长度限制省略）\n", entry.omitted)
		}
		out.WriteString(entry.body)
		out.WriteString("\n")
	}
	return out.String()
}

// prepareSessions 过滤没有有效消息的会话，并按消息原顺序生成截断后的消息行。
func prepareSessions(sessions []session.Session) []preparedSession {
	out := make([]preparedSession, 0, len(sessions))
	for _, s := range sessions {
		lines := make([]sessionLine, 0, len(s.Messages))
		for _, m := range s.Messages {
			var prefix string
			switch m.Role {
			case session.RoleUser:
				prefix = "用户："
			case session.RoleAssistant:
				prefix = "助手："
			default:
				continue
			}
			text := strings.TrimSpace(m.Text)
			if text == "" {
				continue
			}
			text = cutSessionMessage(text)
			line := prefix + text
			lines = append(lines, sessionLine{text: line, rune: len([]rune(line))})
		}
		if len(lines) > 0 {
			out = append(out, preparedSession{session: s, lines: lines})
		}
	}
	return out
}

// formatSessionHeader 生成会话标题；跨天时结束时间带日期。
func formatSessionHeader(s session.Session, number int) string {
	end := s.End.Format("15:04")
	if s.Start.Format("2006-01-02") != s.End.Format("2006-01-02") {
		end = s.End.Format("01-02 15:04")
	}
	return fmt.Sprintf("会话 %d（%s–%s）", number, s.Start.Format("2006-01-02 15:04"), end)
}

// cutSessionMessage 把单条消息截到 maxMessageChars 字以内。
func cutSessionMessage(text string) string {
	r := []rune(text)
	if len(r) <= maxMessageChars {
		return text
	}
	return string(r[:maxMessageChars]) + "…"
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
