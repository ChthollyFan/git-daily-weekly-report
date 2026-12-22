package prompt

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/session"
)

func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local)
}

func makeSession(id string, start, end time.Time, msgs ...session.Message) session.Session {
	return session.Session{ID: id, Start: start, End: end, Messages: msgs}
}

// TestBuildAppendsSessionsAfterCommits 验证有会话时追加在 Git 段之后、沿用原体裁且不再只输出标题。
func TestBuildAppendsSessionsAfterCommits(t *testing.T) {
	sessions := []session.Session{makeSession("s1", at(1, 10, 0), at(1, 10, 5),
		session.Message{Role: session.RoleUser, Text: "今天只跑了测试", Time: at(1, 10, 0)},
		session.Message{Role: session.RoleAssistant, Text: "测试通过", Time: at(1, 10, 5)},
	)}
	msgs := Build(Input{
		Kind:     collect.KindDaily,
		Range:    collect.DateRange{Start: at(1, 0, 0), End: at(1, 0, 0)},
		RepoName: "demo",
		Style:    "s",
		Commits:  sampleCommits(1),
		Sessions: sessions,
	})
	user := msgs[1].Content
	gitAt := strings.Index(user, "提交记录（新到旧）：")
	sessAt := strings.Index(user, "会话记录：")
	if gitAt < 0 || sessAt < 0 || sessAt < gitAt {
		t.Fatalf("会话段应跟在 Git 段之后:\n%s", user)
	}
	if !strings.Contains(user, "会话 1（2026-12-01 10:00–10:05）") {
		t.Fatalf("会话标题或时间格式不对:\n%s", user)
	}
	if !strings.Contains(user, "用户：今天只跑了测试\n\n助手：测试通过") {
		t.Fatalf("消息正文与空行格式不对:\n%s", user)
	}
	if strings.Contains(user, "只输出标题") || strings.Contains(user, "会话 ID") {
		t.Fatalf("有会话时不应出现只输出标题兜底或来源标记:\n%s", user)
	}
}

// TestBuildSessionsWithoutGit 验证没有提交和改动但有会话时不再走空内容兜底。
func TestBuildSessionsWithoutGit(t *testing.T) {
	sessions := []session.Session{makeSession("s1", at(1, 9, 0), at(1, 9, 5),
		session.Message{Role: session.RoleUser, Text: "帮我排查构建脚本", Time: at(1, 9, 0)},
	)}
	msgs := Build(Input{Kind: collect.KindDaily, RepoName: "demo", Style: "s", Sessions: sessions})
	user := msgs[1].Content
	if strings.Contains(user, "只输出标题") || strings.Contains(user, "本期没有提交") {
		t.Fatalf("有会话时不应输出空内容兜底:\n%s", user)
	}
	if !strings.Contains(user, "会话记录：") || !strings.Contains(user, "用户：帮我排查构建脚本") {
		t.Fatalf("应包含会话正文:\n%s", user)
	}
}

// TestBuildKeepsWorktreeAndSessions 验证未提交改动与会话同时存在时两者都保留。
func TestBuildKeepsWorktreeAndSessions(t *testing.T) {
	sessions := []session.Session{makeSession("s1", at(1, 9, 0), at(1, 9, 5),
		session.Message{Role: session.RoleAssistant, Text: "已补完测试", Time: at(1, 9, 5)},
	)}
	msgs := Build(Input{
		Kind:     collect.KindDaily,
		RepoName: "demo",
		Style:    "s",
		Worktree: []string{" M app/main.go"},
		Sessions: sessions,
	})
	user := msgs[1].Content
	if !strings.Contains(user, "以下文件有未提交的改动") || !strings.Contains(user, "会话记录：") {
		t.Fatalf("未提交改动与会话应同时保留:\n%s", user)
	}
}

// TestRenderSessionsCrossDayHeader 验证跨天会话结束时间带日期，且用 en dash。
func TestRenderSessionsCrossDayHeader(t *testing.T) {
	s := makeSession("s1", at(1, 23, 50), at(2, 0, 10),
		session.Message{Role: session.RoleUser, Text: "跨天排查", Time: at(1, 23, 50)},
	)
	out := renderSessions([]session.Session{s}, 0)
	if !strings.Contains(out, "会话 1（2026-12-01 23:50–12-02 00:10）") {
		t.Fatalf("跨天标题格式不对:\n%s", out)
	}
}

// TestRenderSessionsOrdersByStart 验证会话按开始时间从早到晚排列并依次编号。
func TestRenderSessionsOrdersByStart(t *testing.T) {
	late := makeSession("b", at(1, 14, 0), at(1, 14, 5),
		session.Message{Role: session.RoleAssistant, Text: "较新会话", Time: at(1, 14, 5)},
	)
	early := makeSession("a", at(1, 9, 0), at(1, 9, 5),
		session.Message{Role: session.RoleUser, Text: "较早会话", Time: at(1, 9, 0)},
	)
	out := renderSessions([]session.Session{late, early}, 0)
	if strings.Index(out, "较早会话") > strings.Index(out, "较新会话") {
		t.Fatalf("应按时间正序输出:\n%s", out)
	}
	if !strings.Contains(out, "会话 1（2026-12-01 09:00–09:05）") || !strings.Contains(out, "会话 2（2026-12-01 14:00–14:05）") {
		t.Fatalf("编号应从早到晚:\n%s", out)
	}
}

// TestRenderSessionsTruncatesMessage 验证单条消息超长时保留开头 2000 字加省略号。
func TestRenderSessionsTruncatesMessage(t *testing.T) {
	long := strings.Repeat("字", maxMessageChars+500)
	s := makeSession("s1", at(1, 9, 0), at(1, 9, 5),
		session.Message{Role: session.RoleUser, Text: long, Time: at(1, 9, 0)},
	)
	out := renderSessions([]session.Session{s}, 0)
	if !strings.Contains(out, strings.Repeat("字", maxMessageChars)+"…") {
		t.Fatal("单条消息应截到 2000 字并加省略号")
	}
	if strings.Contains(out, strings.Repeat("字", maxMessageChars+1)) {
		t.Fatal("单条消息保留长度不应超过 2000 字")
	}
}

// TestRenderSessionsOmitsEarlierMessages 验证单会话超 8000 字时保留最新消息并注明更早消息条数。
func TestRenderSessionsOmitsEarlierMessages(t *testing.T) {
	var msgs []session.Message
	for i := 0; i < 5; i++ {
		msgs = append(msgs, session.Message{
			Role: session.RoleUser,
			Text: fmt.Sprintf("第%d条", i+1) + strings.Repeat("甲", 1800),
			Time: at(1, 9, i),
		})
	}
	s := makeSession("s1", at(1, 9, 0), at(1, 9, 5), msgs...)
	out := renderSessions([]session.Session{s}, 0)
	if !strings.Contains(out, "（该会话更早的 ") {
		t.Fatalf("应注明单会话省略条数:\n%s", out[:min(200, len(out))])
	}
	if !strings.Contains(out, "第5条") {
		t.Fatal("最新一条消息应保留")
	}
	if strings.Contains(out, "第1条") {
		t.Fatal("最早的消息应被省略")
	}
}

// TestRenderSessionsBudgetOmitsOlderSessions 验证预算只够一条时保留最新会话并注明省略会话数。
func TestRenderSessionsBudgetOmitsOlderSessions(t *testing.T) {
	old := makeSession("a", at(1, 9, 0), at(1, 9, 5),
		session.Message{Role: session.RoleUser, Text: "旧会话", Time: at(1, 9, 0)},
	)
	latest := makeSession("b", at(1, 14, 0), at(1, 14, 5),
		session.Message{Role: session.RoleUser, Text: "新会话", Time: at(1, 14, 5)},
	)
	header := len([]rune("会话 1（2026-12-01 14:00–14:05）"))
	line := len([]rune("用户：新会话"))
	bodyBudget := len([]rune("会话记录：\n")) + header + 1 + line + 1
	out := renderSessions([]session.Session{old, latest}, maxTotalChars-bodyBudget)
	if !strings.Contains(out, "（更早的 1 个会话因长度限制省略）") {
		t.Fatalf("应省略更早的一个会话:\n%s", out)
	}
	if !strings.Contains(out, "新会话") || strings.Contains(out, "旧会话") {
		t.Fatalf("应保留最新会话、丢弃旧会话:\n%s", out)
	}
}

// TestRenderSessionsNoBudget 验证 Git 占满预算或预算不足标题长度时只给省略说明。
func TestRenderSessionsNoBudget(t *testing.T) {
	a := makeSession("a", at(1, 9, 0), at(1, 9, 5), session.Message{Role: session.RoleUser, Text: "甲", Time: at(1, 9, 0)})
	b := makeSession("b", at(1, 10, 0), at(1, 10, 5), session.Message{Role: session.RoleUser, Text: "乙", Time: at(1, 10, 0)})
	out := renderSessions([]session.Session{a, b}, maxTotalChars)
	if out != "（更早的 2 个会话因长度限制省略）\n" {
		t.Fatalf("预算为零时应只输出会话省略说明，实际 %q", out)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
