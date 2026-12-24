package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestMotionTransitions checks that the state changes users see every day
// animate from and to somewhere, then settle, without leaving untracked reads.
func TestMotionTransitions(t *testing.T) {
	a := fixtureApp()
	a.view, a.loadedView, a.reader.Open = "library", "library", false
	a.pageRefreshAt = time.Now().Add(time.Hour)
	tt := ui.NewTester(a.View, 1280, 840)
	tt.Frame()

	// Sidebar page switch.
	if err := tt.Click("今天"); err != nil {
		t.Fatal(err)
	}
	if !tt.Animating() {
		t.Fatal("page switch did not animate")
	}
	if err := tt.Click("内容库"); err != nil { // interrupt mid-flight
		t.Fatal(err)
	}
	if !tt.Animating() {
		t.Fatal("interrupted page switch did not animate")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.Animating() {
		t.Fatal("page switch did not settle")
	}

	// Reader opens, then closes; both directions animate.
	if err := tt.Click("第二条内容"); err != nil {
		t.Fatal(err)
	}
	if !a.reader.Open || !tt.Animating() {
		t.Fatalf("reader open: open=%v animating=%v", a.reader.Open, tt.Animating())
	}
	tt.Advance(400 * time.Millisecond)
	if tt.Animating() {
		t.Fatal("reader open did not settle")
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if a.reader.Open || !tt.Animating() {
		t.Fatalf("reader close: open=%v animating=%v", a.reader.Open, tt.Animating())
	}
	tt.Advance(300 * time.Millisecond)
	if tt.Animating() {
		t.Fatal("reader close did not settle")
	}

	// Dialog opens and closes through its own animation.
	a.action(func() { a.navigate("sources") })()
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("添加数据源"); err != nil {
		t.Fatal(err)
	}
	if !a.sourceDialogOpen || !tt.Animating() {
		t.Fatalf("source dialog open: open=%v animating=%v", a.sourceDialogOpen, tt.Animating())
	}
	tt.Advance(400 * time.Millisecond)
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if a.sourceDialogOpen {
		t.Fatal("source dialog did not close")
	}
	if !tt.Animating() {
		t.Fatal("source dialog close did not animate out")
	}
	tt.Advance(300 * time.Millisecond)

	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked reads: %v", got)
	}
}

func TestMotionOnboardingModalAnimatesOut(t *testing.T) {
	a := fixtureApp()
	a.onboardingOpen = true
	a.onboardingStep = 0
	a.onboardingStepShown = -1
	a.pageRefreshAt = time.Now().Add(time.Hour)
	tt := ui.NewTester(a.View, 1280, 840)
	tt.Frame()
	if !tt.HasText("开始设置") {
		t.Fatal("onboarding did not open")
	}
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("跳过引导"); err != nil {
		t.Fatal(err)
	}
	if a.onboardingOpen {
		t.Fatal("onboarding did not close")
	}
	if !tt.Animating() {
		t.Fatal("onboarding close did not animate out")
	}
	tt.Advance(300 * time.Millisecond)
	if tt.Animating() {
		t.Fatal("onboarding close did not settle")
	}
}

func TestMotionToast(t *testing.T) {
	a := fixtureApp()
	a.pageRefreshAt = time.Now().Add(time.Hour)
	tt := ui.NewTester(a.View, 1280, 840)
	tt.Frame()
	a.uiContext.AddToast(ui.Toast{Title: "已收藏", Type: "info", Timeout: 2500 * time.Millisecond})
	tt.Frame()
	if !tt.HasText("已收藏") {
		t.Fatal("toast not shown")
	}
	if !tt.Animating() {
		t.Fatal("toast did not animate in")
	}
	tt.Advance(300 * time.Millisecond)
	if tt.Animating() {
		t.Fatal("toast did not settle")
	}
	tt.Advance(3 * time.Second)
	tt.Frame()
	if tt.HasText("已收藏") {
		t.Fatal("toast stayed past its timeout")
	}
}

func TestMotionReducedMotionKeepsPlace(t *testing.T) {
	b := fixtureApp()
	b.view = "sources"
	b.sourceDialogOpen = false
	b.openSourceDialog(nil)
	tt := ui.NewTesterWith(b.View, 1180, 780, ui.TesterOptions{ReduceMotion: true})
	tt.Frame()
	before, _ := tt.Find("添加数据源")
	tt.Advance(30 * time.Millisecond)
	after, _ := tt.Find("添加数据源")
	if before != after {
		t.Fatalf("reduced motion moved a dialog surface: %+v -> %+v", before, after)
	}
}

// TestMotionHoverDoesNotRelayout checks that hover feedback stays paint-only,
// so long feeds do not reflow while the pointer crosses rows.
func TestMotionHoverDoesNotRelayout(t *testing.T) {
	a := fixtureApp()
	a.view, a.loadedView = "library", "library"
	a.pageRefreshAt = time.Now().Add(time.Hour)
	tt := ui.NewTester(a.View, 1280, 840)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if err := tt.Hover("今天"); err != nil {
		t.Fatal(err)
	}
	before := tt.Stats()
	tt.Advance(250 * time.Millisecond)
	after := tt.Stats()
	if after.Arranged != before.Arranged {
		t.Fatalf("hover relaid out: Arranged %d -> %d", before.Arranged, after.Arranged)
	}
}
