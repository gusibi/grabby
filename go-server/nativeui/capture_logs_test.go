package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCaptureLogsDialogRender(t *testing.T) {
	a := fixtureApp()
	a.view = "news"
	a.captureLogsOpen = true
	a.captureLogs = []CaptureLog{{
		ID:         1,
		Action:     "extract",
		Target:     "https://example.com/article",
		Title:      "Example article",
		Status:     "success",
		Summary:    "提取网页正文成功 · 120 字符",
		Count:      120,
		DurationMS: 800,
		CreatedAt:  time.Now(),
	}}
	tester := ui.NewTester(a.View, 1180, 780)
	tester.Frame()
	for _, want := range []string{"抓取日志", "网页提取", "Example article", "提取网页正文成功"} {
		if !tester.HasText(want) {
			t.Fatalf("capture log dialog missing %q", want)
		}
	}
}

func TestCaptureLogsListFromNewsPage(t *testing.T) {
	a := fixtureApp()
	a.view = "news"
	tester := ui.NewTester(a.View, 1180, 780)
	tester.Frame()
	if !tester.HasText("查看抓取日志") {
		t.Fatal("news page should offer the capture log entry")
	}
	if err := tester.Click("查看抓取日志"); err != nil {
		t.Fatal(err)
	}
	if !a.captureLogsOpen {
		t.Fatal("clicking View capture log should open the dialog")
	}
}

func TestCaptureLogsDialogFiltersByStatus(t *testing.T) {
	a := fixtureApp()
	a.view = "news"
	a.captureLogsOpen = true
	now := time.Now()
	a.captureLogs = []CaptureLog{
		{ID: 1, Action: "extract", Target: "https://example.com/a", Title: "First article", Status: "success", Summary: "提取网页正文成功", Count: 120, CreatedAt: now},
		{ID: 2, Action: "screenshot", Target: "https://example.com/b", Title: "Second article", Status: "error", ErrorMessage: "页面加载超时", CreatedAt: now.Add(-time.Hour)},
	}
	tester := ui.NewTester(a.View, 1180, 780)
	tester.Frame()
	for _, want := range []string{"First article", "Second article", "页面加载超时", "今天"} {
		if !tester.HasText(want) {
			t.Fatalf("capture log dialog missing %q before filtering", want)
		}
	}
	if err := tester.Click("失败 1"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if a.captureLogFilter != captureFilterFailed {
		t.Fatalf("filter = %q, want %q", a.captureLogFilter, captureFilterFailed)
	}
	if tester.HasText("First article") {
		t.Fatal("successful capture should be hidden by the failed filter")
	}
	if !tester.HasText("Second article") {
		t.Fatal("failed capture should stay visible under the failed filter")
	}
	if err := tester.Click("成功 1"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if tester.HasText("Second article") {
		t.Fatal("failed capture should be hidden by the success filter")
	}
}
