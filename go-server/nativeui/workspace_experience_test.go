package nativeui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"go-server/internal/domain/curation"
)

func TestFirstRunHomeShowsTopThreeWithReasonsAndEvidence(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	w := newEditorialDesk()
	w.ID = 1
	w.Name = "AI 工具"
	w.Goal = "AI 工具与实战工作流"
	w.Brief.Platform = "X"
	now := time.Now()
	var topics []deskTopic
	for i, title := range []string{"选题 A：最值得做", "选题 B：增长最快", "选题 C：多来源验证", "选题 D：不应出现"} {
		it := Item{ID: int64(100 + i), SourceID: fmt.Sprintf("src-%d", i), OriginSource: fmt.Sprintf("来源 %d", i), Title: title, URL: fmt.Sprintf("https://example.com/first-%d", i), FetchedAt: now}
		topics = append(topics, deskTopic{
			items: []Item{it}, sources: 3, independentSources: 2, score: 90 - i*10, rawQuality: 8,
			latest: now, firstPublished: now.Add(-time.Hour), rank: i + 1, status: "",
		})
	}
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, topics: topics, count: 4, updated: now}
	tester := ui.NewTester(a.View, 1280, 900)
	tester.Frame()
	joined := strings.Join(tester.Texts(), "\n")
	for _, want := range []string{
		"今天最值得做的 3 个选题",
		"选题 A：最值得做",
		"选题 B：增长最快",
		"选题 C：多来源验证",
		"用 AI 写这一篇",
		"独立来源",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("first-run home missing %q\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "选题 D：不应出现") {
		t.Fatalf("first-run home should cap at top 3 topics")
	}
	if err := tester.Click("浏览全部话题"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !a.desk.allTopics {
		t.Fatal("browse all topics did not leave first-run home")
	}
}

func TestDraftEditorShowsSentenceSourcesFitAndPublishRecovery(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	w := newEditorialDesk()
	w.ID = 1
	w.Name = "AI 工具"
	now := time.Now()
	longBody := strings.Repeat("这是一句超过平台字数限制的正文内容，需要压缩。", 12)
	published := now.Add(-time.Hour)
	r := curation.Result{
		ID: 1, Title: "一篇很长的 X 短帖", Format: "post", Platform: "X",
		Draft: longBody + "待核实结论在这里。", Link: "https://x.com/demo/status/1", PublishedAt: &published,
		Created: now, Revision: 1,
		SentenceRefs: []curation.SentenceRef{
			{Text: "这是一句超过平台字数限制的正文内容", Evidence: []curation.Evidence{{ID: 1, Title: "来源一", Source: "Source One", URL: "https://example.com/1"}}},
			{Text: "待核实结论在这里。", Unverified: true, Note: "无直接来源支撑，发布前请核实"},
		},
	}
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, results: []curation.Result{r}, history: true, published: true, output: 0, updated: now}
	tester := ui.NewTester(a.View, 1280, 900)
	tester.Frame()
	joined := strings.Join(tester.Texts(), "\n")
	for _, want := range []string{
		"逐句来源",
		"已标注 2 句",
		"1 句待核实",
		"待核实",
		"一键压缩到平台限制",
		"链接已保存。发布 24 小时后回来填写阅读/点赞数，在「复盘」查看表现趋势。",
		"清除链接（移回草稿）",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("draft editor missing %q\n%s", want, joined)
		}
	}
}
