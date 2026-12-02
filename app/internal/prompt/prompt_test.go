package prompt

import (
	"strings"
	"testing"
	"time"

	"github.com/ChthollyFan/git-daily-weekly-report/app/internal/collect"
)

func sampleCommits(n int) []collect.Commit {
	out := make([]collect.Commit, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, collect.Commit{
			Hash:    "abc1234",
			TimeStr: "2026-12-01 10:00",
			Subject: "feat: 改动若干",
			Body:    "正文",
		})
	}
	return out
}

func TestBuildIncludesStyleAndPreferences(t *testing.T) {
	msgs := Build(Input{
		Kind:        collect.KindDaily,
		Range:       collect.DateRange{Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local), End: time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)},
		RepoName:    "demo",
		Style:       "每条动词开头，用 1、2、3 编号",
		Preferences: "- [风格] 避免夸张形容词（来源：2026-11-20）",
		Commits:     sampleCommits(2),
	})
	if len(msgs) != 2 {
		t.Fatalf("应该是 system + user 两条，实际 %d", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[1].Role != "user" {
		t.Fatalf("角色顺序不对: %s / %s", msgs[0].Role, msgs[1].Role)
	}
	if !strings.Contains(msgs[0].Content, "每条动词开头") {
		t.Fatal("system 里少了风格规则")
	}
	if !strings.Contains(msgs[0].Content, "避免夸张形容词") {
		t.Fatal("system 里少了用户偏好")
	}
	if !strings.Contains(msgs[1].Content, "改动若干") {
		t.Fatal("user 里少了提交内容")
	}
}

func TestBuildSkipsEmptyPreferences(t *testing.T) {
	msgs := Build(Input{Kind: collect.KindDaily, RepoName: "demo", Style: "s", Commits: sampleCommits(1)})
	if strings.Contains(msgs[0].Content, "用户偏好") {
		t.Fatal("没有偏好时不该出现偏好段")
	}
}

func TestBuildMentionsEmptyCommits(t *testing.T) {
	msgs := Build(Input{Kind: collect.KindWeekly, RepoName: "demo", Style: "s"})
	if !strings.Contains(msgs[1].Content, "本期没有提交") {
		t.Fatalf("空提交时要点明，实际:\n%s", msgs[1].Content)
	}
}

func TestSummarizeCommitsTruncatesLongMessage(t *testing.T) {
	long := strings.Repeat("很长的提交说明", 200)
	cs := []collect.Commit{{Hash: "abc1234", Subject: "feat: x", Body: long}}
	text, omitted := SummarizeCommits(cs)
	if omitted != 0 {
		t.Fatalf("只有一条时不该省略，实际省略 %d", omitted)
	}
	if len([]rune(text)) > maxCommitMsg+100 {
		t.Fatalf("单条提交没有截断，长度 %d", len([]rune(text)))
	}
}

func TestSummarizeCommitsOmitsOldest(t *testing.T) {
	cs := make([]collect.Commit, 0, 600)
	for i := 0; i < 600; i++ {
		cs = append(cs, collect.Commit{
			Hash:    "h",
			TimeStr: "2026-12-01 10:00",
			Subject: strings.Repeat("提交标题", 30),
		})
	}
	text, omitted := SummarizeCommits(cs)
	if omitted == 0 {
		t.Fatal("超长时应省略最早的一部分")
	}
	if len([]rune(text)) > maxTotalChars+200 {
		t.Fatalf("总长超限: %d", len([]rune(text)))
	}
	if !strings.Contains(text, "省略") {
		t.Fatal("应注明省略条数")
	}
}

func TestBuildIncludesWorktree(t *testing.T) {
	msgs := Build(Input{
		Kind:     collect.KindDaily,
		RepoName: "demo",
		Style:    "s",
		Worktree: []string{" M app/main.go", "?? app/internal/prompt/style.md"},
	})
	if !strings.Contains(msgs[1].Content, "未提交的改动") {
		t.Fatalf("有工作区改动时要在提示词里点明，实际:\n%s", msgs[1].Content)
	}
	if !strings.Contains(msgs[1].Content, "app/main.go") {
		t.Fatal("user 消息里少了工作区改动的文件名")
	}
}

func TestBuildStaysQuietWhenNothingToReport(t *testing.T) {
	msgs := Build(Input{Kind: collect.KindDaily, RepoName: "demo", Style: "s"})
	if !strings.Contains(msgs[1].Content, "本期没有提交记录") {
		t.Fatalf("什么都没有时要明确说明，实际:\n%s", msgs[1].Content)
	}
	if strings.Contains(msgs[1].Content, "补 1-2 条") {
		t.Fatal("不该再要求模型硬凑内容")
	}
}

func TestNormalizeCollapsesBlankLines(t *testing.T) {
	got := Normalize("今日工作总结\n\n1、编写 xxx\n\n2、优化 yyy\n")
	want := "今日工作总结\n1、编写 xxx\n2、优化 yyy"
	if got != want {
		t.Fatalf("规整结果不对:\n got=%q\nwant=%q", got, want)
	}
}
