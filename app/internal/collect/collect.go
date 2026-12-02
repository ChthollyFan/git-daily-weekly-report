package collect

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Commit 是采集回来的单条提交。
type Commit struct {
	Hash    string
	Author  string
	Email   string
	TimeStr string
	Subject string
	Body    string
}

// Options 是一次采集的输入。
type Options struct {
	RepoPath        string
	Range           DateRange
	BranchScope     string   // current 只看当前分支，all 看全部分支
	AuthorEmails    []string // 为空表示不按作者过滤
	IncludeWorktree bool     // 是否把未提交改动带回来
}

// Result 是一次采集的输出。
type Result struct {
	Repo     string
	Branch   string
	Commits  []Commit
	Worktree []string
}

// Collect 从本地仓库读取区间内的提交。
// 非 git 目录返回错误；区间内没有提交返回空列表而不是错误。
func Collect(ctx context.Context, opts Options) (Result, error) {
	// 先确认机器上装了 git：缺少 git 时后续命令都会启动失败，
	// 只报「不是 git 仓库」会让用户以为是目录选错了。
	if _, err := exec.LookPath("git"); err != nil {
		return Result{}, fmt.Errorf("没有找到 git 命令，请先安装 Git 并确保它在 PATH 里")
	}

	if _, err := runGit(ctx, opts.RepoPath, "rev-parse", "--show-toplevel"); err != nil {
		return Result{}, fmt.Errorf("不是 git 仓库: %s", opts.RepoPath)
	}

	branch, _ := runGit(ctx, opts.RepoPath, "rev-parse", "--abbrev-ref", "HEAD")
	res := Result{Repo: opts.RepoPath, Branch: strings.TrimSpace(branch)}

	args := []string{"log", "--date=iso-strict",
		"--format=%H%x00%an%x00%ae%x00%aI%x00%s%x00%b%x01",
		"--since=" + opts.Range.Start.Format("2006-01-02") + " 00:00:00",
		"--until=" + opts.Range.End.AddDate(0, 0, 1).Format("2006-01-02") + " 00:00:00",
	}
	if opts.BranchScope != "all" {
		args = append(args, "HEAD")
	}
	// 空仓库还没有任何提交时 HEAD 不存在，此时直接返回空列表，不当成错误。
	if _, err := runGit(ctx, opts.RepoPath, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		out, err := runGit(ctx, opts.RepoPath, args...)
		if err != nil {
			return Result{}, fmt.Errorf("读取提交失败: %w", err)
		}
		res.Commits = parseLog(out, opts.AuthorEmails)
	}

	if opts.IncludeWorktree && !opts.Range.End.Before(today()) {
		status, _ := runGit(ctx, opts.RepoPath, "status", "--porcelain")
		for _, line := range strings.Split(status, "\n") {
			if strings.TrimSpace(line) != "" {
				res.Worktree = append(res.Worktree, line)
			}
		}
	}
	return res, nil
}

// parseLog 按双向分隔符切开 git log 输出。
// 用 \x00 分字段、\x01 分记录，避免提交消息里的任何符号撑破解析。
func parseLog(raw string, emails []string) []Commit {
	var commits []Commit
	for _, record := range strings.Split(raw, "\x01") {
		record = strings.TrimSpace(record)
		if record == "" {
			continue
		}
		fields := strings.Split(record, "\x00")
		if len(fields) < 6 {
			continue
		}
		c := Commit{
			Hash: fields[0], Author: fields[1], Email: fields[2],
			TimeStr: fields[3], Subject: fields[4], Body: strings.TrimSpace(fields[5]),
		}
		if len(emails) > 0 && !containsEmail(emails, c.Email) {
			continue
		}
		commits = append(commits, c)
	}
	return commits
}

func containsEmail(list []string, email string) bool {
	for _, e := range list {
		if strings.EqualFold(strings.TrimSpace(e), email) {
			return true
		}
	}
	return false
}

func today() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

// runGit 执行一条 git 命令并返回标准输出。
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
