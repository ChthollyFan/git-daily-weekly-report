package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleReport() Report {
	return Report{
		Date: "2026-12-02", Kind: "weekly", CardID: "abcd1234",
		Repo: "/work/demo", Branch: "main", Model: "deepseek-chat",
		TokensIn: 1842, TokensOut: 316, ElapsedMS: 12400,
		GeneratedAt: "2026-12-02T14:00:00+08:00",
		Body:        "本周工作总结\n1、完成采集层\n2、修掉两个空指针",
	}
}

func TestWriteAndReadReport(t *testing.T) {
	s := newStore(t)
	path, err := s.WriteReport("demo", sampleReport())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "2026-12-02-weekly.md" {
		t.Fatalf("文件命名不对: %s", path)
	}
	got, err := ReadReport(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.TokensIn != 1842 || got.Model != "deepseek-chat" || got.Kind != "weekly" {
		t.Fatalf("元数据回读不一致: %+v", got)
	}
	if !strings.Contains(got.Body, "完成采集层") {
		t.Fatalf("正文回读丢失: %q", got.Body)
	}
}

func TestReportBodyWithHorizontalRuleIsNotConfused(t *testing.T) {
	s := newStore(t)
	r := sampleReport()
	r.Body = "本周工作总结\n---\n1、正文里的分隔线不该被当成 front matter"
	path, err := s.WriteReport("demo", r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadReport(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Body, "正文里的分隔线") {
		t.Fatalf("正文被截断: %q", got.Body)
	}
}

func TestWriteReportOverwritesSameDay(t *testing.T) {
	s := newStore(t)
	first := sampleReport()
	first.Body = "第一次"
	path, _ := s.WriteReport("demo", first)

	second := sampleReport()
	second.Body = "第二次"
	if _, err := s.WriteReport("demo", second); err != nil {
		t.Fatal(err)
	}
	got, _ := ReadReport(path)
	if got.Body != "第二次" {
		t.Fatalf("同日应覆盖，实际 %q", got.Body)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("落盘后不该留下 .tmp")
	}
}

func TestListReportsSortedDesc(t *testing.T) {
	s := newStore(t)
	for _, d := range []string{"2026-11-30", "2026-12-02", "2026-12-01"} {
		r := sampleReport()
		r.Date = d
		if _, err := s.WriteReport("demo", r); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListReports("demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("应有 3 份，实际 %d", len(list))
	}
	if list[0].Date != "2026-12-02" {
		t.Fatalf("应按日期倒序，首条是 %s", list[0].Date)
	}
}

func TestListReportsMissingDirIsEmpty(t *testing.T) {
	list, err := newStore(t).ListReports("never-created")
	if err != nil {
		t.Fatalf("目录不存在不该报错: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("应为空，实际 %d", len(list))
	}
}
