package nativeui

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

// Type alone bypasses shortcut dispatch. Check the key-down separately:
// a swallowed key invalidates the app even when its action is a no-op.
func checkTriageTyping(t *testing.T, a *App, tt *ui.Tester, value *string) {
	t.Helper()
	before := *value
	for i, k := range []ui.Key{ui.KeyJ, ui.KeyK, ui.KeyO, ui.KeyS, ui.KeyL, ui.KeyE, ui.KeyX} {
		rev := a.viewRevision.Peek()
		tt.KeyPress(0, k)
		if rev != a.viewRevision.Peek() {
			t.Fatalf("shortcut consumed %c while typing", "jkoslex"[i])
		}
		tt.Type("jkoslex"[i : i+1])
		tt.KeyRelease(0, k)
	}
	if *value != before+"jkoslex" {
		t.Fatalf("wrong text %q", *value)
	}
}

func TestTriageSearchFocus(t *testing.T) {
	for _, view := range []string{"today", "library", "subscriptions"} {
		t.Run(view, func(t *testing.T) {
			a := fixtureApp()
			a.view = view
			a.reader.Open = false
			a.todayTab = 1
			tt := ui.NewTester(a.View, 1280, 820)
			tt.Frame()
			if err := tt.Focus("搜索"); err != nil {
				t.Fatal(err)
			}
			checkTriageTyping(t, a, tt, &a.searchDraft)
			tt.Key(0, ui.KeyTab)
			if tt.Focused("搜索") {
				t.Fatal("search still focused")
			}
			rev := a.viewRevision.Peek()
			tt.Key(0, ui.KeyJ)
			if rev == a.viewRevision.Peek() {
				t.Fatal("J not restored after leaving search")
			}
		})
	}
}
func TestTriageWorkspaceTyping(t *testing.T) {
	a := fixtureApp()
	a.view = "library"
	a.reader.Open = false
	a.desk.editing = true
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	if err := tt.Click("工作台"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("工作台名称"); err != nil {
		t.Fatal(err)
	}
	checkTriageTyping(t, a, tt, &a.desk.draft.Name)
	tt.Key(ui.Cmd, ui.Key2)
	if a.view != "library" {
		t.Fatal("Cmd+2 should still navigate")
	}
}
func TestTriageMultilineTyping(t *testing.T) {
	a := fixtureApp()
	a.view = "settings"
	var draft string
	tt := ui.NewTester(func() {
		a.viewRevision = ui.NewSignal(uint64(0))
		a.bindShortcuts()
		textArea(&draft).Label("draft")
	}, 500, 300)
	tt.Frame()
	if err := tt.Focus("draft"); err != nil {
		t.Fatal(err)
	}
	checkTriageTyping(t, a, tt, &draft)
}
