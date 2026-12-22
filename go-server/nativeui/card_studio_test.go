package nativeui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"go-server/internal/domain/curation"
)

func TestCardStudioOpensInAppAndReturnsToWorkspace(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	w := newEditorialDesk()
	w.ID = 1
	w.Name = "AI 工具"
	now := time.Now()
	r := curation.Result{
		ID: 1, Revision: 1, Title: "卡片测试标题", Draft: "卡片正文内容", Platform: "X", Format: "post", Created: now,
	}
	a.desk = workspaceState{
		active: w, list: []curation.Workspace{w}, results: []curation.Result{r},
		history: true, output: 0, updated: now,
	}
	tester := ui.NewTester(a.View, 1280, 900)
	tester.SetTitleBar(ui.TitleBar{Height: 46, Left: 80, Bottom: 30})
	tester.Frame()
	if !tester.HasText("卡片画布 / PNG") {
		t.Fatalf("draft editor missing card studio button: %v", tester.Texts())
	}
	if err := tester.Click("卡片画布 / PNG"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !a.cardStudio.Open {
		t.Fatal("card studio did not open in app")
	}
	if want := "http://127.0.0.1:1/api/workspaces/1/drafts/1/cards"; a.cardStudio.URL != want {
		t.Fatalf("card studio URL = %q, want %q", a.cardStudio.URL, want)
	}
	if a.cardStudio.WorkspaceID != 1 || a.cardStudio.DraftID != 1 || a.cardStudio.Title != "卡片测试标题" {
		t.Fatalf("card studio state = %+v", a.cardStudio)
	}
	if rect, ok := tester.Find("← 返回工作台"); !ok || rect.X < 80 {
		t.Fatalf("studio back button rect = %+v (found=%v), want clear of the title bar controls", rect, ok)
	}
	joined := strings.Join(tester.Texts(), "\n")
	for _, want := range []string{"返回工作台", "重新加载", "卡片画布 / PNG", "卡片测试标题", "正在加载卡片画布"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("in-app card studio missing %q\n%s", want, joined)
		}
	}
	if err := tester.Click("← 返回工作台"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if a.cardStudio.Open || a.cardStudio.URL != "" {
		t.Fatalf("card studio did not close: %+v", a.cardStudio)
	}
	if tester.HasText("返回工作台") {
		t.Fatalf("card studio header still shown after closing")
	}
	if !tester.HasText("卡片画布 / PNG") {
		t.Fatalf("workspace draft editor did not return after closing: %v", tester.Texts())
	}
}

func TestCardStudioPreloadScriptAddsInternalToken(t *testing.T) {
	t.Setenv("GRABBY_DESKTOP_INTERNAL_TOKEN", `tok"en`)
	script := cardStudioPreloadScript()
	for _, want := range []string{"window.fetch", `"X-Grabby-Internal"`, `"tok\"en"`, "window.location.origin"} {
		if !strings.Contains(script, want) {
			t.Fatalf("preload script missing %q:\n%s", want, script)
		}
	}
	t.Setenv("GRABBY_DESKTOP_INTERNAL_TOKEN", "")
	if script := cardStudioPreloadScript(); script != "" {
		t.Fatalf("preload script without token = %q, want empty", script)
	}
}
