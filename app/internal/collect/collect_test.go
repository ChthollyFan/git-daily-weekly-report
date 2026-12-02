package collect

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// initRepo 造一个只含一条提交的临时仓库，返回路径。
func initRepo(t *testing.T, email string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=测试", "GIT_AUTHOR_EMAIL="+email,
			"GIT_COMMITTER_NAME=测试", "GIT_COMMITTER_EMAIL="+email,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败: %v %s", args, err, out)
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "feat: 初始化 🚀")
	return dir
}

func todayRange() DateRange {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	return DateRange{Start: day, End: day}
}

func TestCollectEmptyRepoReturnsNoError(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init 失败: %v %s", err, out)
	}

	res, err := Collect(context.Background(), Options{RepoPath: dir, Range: todayRange()})
	if err != nil {
		t.Fatalf("空仓库不该报错: %v", err)
	}
	if len(res.Commits) != 0 {
		t.Fatalf("空仓库不该有提交，实际 %d 条", len(res.Commits))
	}
}

func TestCollectFiltersByAuthorEmail(t *testing.T) {
	dir := initRepo(t, "me@example.com")

	res, err := Collect(context.Background(), Options{
		RepoPath: dir, Range: todayRange(), AuthorEmails: []string{"me@example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Commits) != 1 {
		t.Fatalf("按作者过滤后应有 1 条，实际 %d", len(res.Commits))
	}
	if !strings.Contains(res.Commits[0].Subject, "初始化") {
		t.Fatalf("中文提交消息被破坏: %q", res.Commits[0].Subject)
	}
	if !strings.Contains(res.Commits[0].Subject, "🚀") {
		t.Fatalf("emoji 被破坏: %q", res.Commits[0].Subject)
	}

	other, err := Collect(context.Background(), Options{
		RepoPath: dir, Range: todayRange(), AuthorEmails: []string{"someone@else.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Commits) != 0 {
		t.Fatalf("邮箱不匹配应返回空列表，实际 %d 条", len(other.Commits))
	}
}

func TestCollectWithoutGitGivesFriendlyError(t *testing.T) {
	// 清空 PATH 模拟没装 git 的机器：报错必须说清要装 git，
	// 而不是把 exec 的英文原文伪装成「不是 git 仓库」。
	t.Setenv("PATH", "")
	_, err := Collect(context.Background(), Options{RepoPath: t.TempDir(), Range: todayRange()})
	if err == nil {
		t.Fatal("没装 git 时必须报错")
	}
	if !strings.Contains(err.Error(), "没有找到 git 命令") {
		t.Fatalf("错误应提示安装 git，实际 %q", err)
	}
}

func TestCollectRejectsNonGitDir(t *testing.T) {
	if _, err := Collect(context.Background(), Options{RepoPath: t.TempDir(), Range: todayRange()}); err == nil {
		t.Fatal("非 git 目录必须报错")
	}
}

func TestCollectReportsWorktreeChanges(t *testing.T) {
	dir := initRepo(t, "me@example.com")
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Collect(context.Background(), Options{
		RepoPath: dir, Range: todayRange(), IncludeWorktree: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Worktree) == 0 {
		t.Fatal("IncludeWorktree 为真时必须带回未提交改动")
	}
}
