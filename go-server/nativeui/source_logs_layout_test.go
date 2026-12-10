package nativeui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSourceLogDialogsKeepContentInsidePanel(t *testing.T) {
	log := FetchLog{
		ID: 24612, StartedAt: time.Now(), Trigger: "scheduled", Status: "partial",
		ItemsFound: 1275, ItemsSkipped: 1274,
		Summary: "发现 1275 条，新增 1，补全 12，跳过 1274，失败 0，文本失败 283。",
	}
	itemTitle := "Junior engineers: don't wait for permission to improve your development workflow"
	url := "https://example.com/watch?track=localized-transcript&signature=" + strings.Repeat("9f8e7d6c5b4a", 14)
	reason := "caption track returned no text after the provider retried a localized caption with a different language"
	for _, size := range []struct{ w, h float32 }{{420, 360}, {1180, 780}} {
		t.Run(fmt.Sprint(size.w), func(t *testing.T) {
			a := fixtureApp()
			a.langPref = LanguageZH
			a.view, a.sourceLogOpen = "sources", true
			a.sourceLogTitle = "Grabby Feed"
			a.sourceLogs = make([]FetchLog, 30)
			for i := range a.sourceLogs {
				a.sourceLogs[i] = log
				a.sourceLogs[i].ID += int64(i)
			}
			detail := &FetchLogDetail{Log: log, Items: make([]FetchLogItem, 15)}
			for i := range detail.Items {
				detail.Items[i] = FetchLogItem{
					Title: itemTitle, URL: url, Status: "kept_existing", ItemID: 2891606 + int64(i), Category: "youtube",
					Texts: []FetchTextResult{{Kind: "transcript", Status: "failed", Source: "youtube_caption", Stage: "access", Reason: reason}},
				}
			}
			tester := ui.NewTester(func() {
				a.View()
				ui.Current().SetThemes(themeFor(true), themeFor(true))
			}, size.w, size.h)
			rect := func(label string) ui.Rect {
				t.Helper()
				got, ok := tester.Find(label)
				if !ok || got.W <= 0 || got.H <= 0 {
					t.Fatalf("%q missing or has empty bounds: %+v", label, got)
				}
				return got
			}
			inside := func(outer ui.Rect, labels ...string) {
				t.Helper()
				for _, label := range labels {
					r := rect(label)
					if r.X < outer.X || r.X+r.W > outer.X+outer.W || r.Y < outer.Y || r.Y+r.H > outer.Y+outer.H {
						t.Fatalf("%q bounds %+v escape panel %+v", label, r, outer)
					}
				}
			}
			screenshot := func(name string) {
				t.Helper()
				if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
					path := filepath.Join(dir, fmt.Sprintf("source-%s-%g.png", name, size.w))
					f, err := os.Create(path)
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, tester.Image()); err != nil {
						t.Fatal(err)
					}
				}
			}

			tester.Frame()
			viewport := ui.Rect{W: size.w, H: size.h}
			logPanel := "抓取日志 · Grabby Feed"
			inside(viewport, logPanel)
			inside(rect(logPanel), "明细", log.Summary, "关闭")
			if a.scrollState("source:logs").MaxY() <= 0 {
				t.Fatal("long log list must scroll within the dialog")
			}
			screenshot("logs")

			a.sourceLogDetail = detail
			a.invalidateView()
			tester.Frame()
			detailPanel := "抓取明细 #24612"
			inside(viewport, detailPanel)
			inside(rect(detailPanel), "← 返回", "关闭")
			// The first record can extend below the viewport at narrow widths.
			// Its title and URL should still fit the scroll area's width.
			for _, label := range []string{itemTitle, url} {
				panel, text := rect(detailPanel), rect(label)
				if text.X < panel.X || text.X+text.W > panel.X+panel.W {
					t.Fatalf("%q exceeds detail panel width: %+v vs %+v", label, text, panel)
				}
			}
			if a.scrollState("source:log-detail").MaxY() <= 0 {
				t.Fatal("long detail list must scroll within the dialog")
			}
			screenshot("details")
			if err := tester.Click("← 返回"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			inside(rect(logPanel), "关闭")
			if err := tester.Click("关闭"); err != nil || a.sourceLogOpen {
				t.Fatalf("close did not dismiss dialog: %v", err)
			}
		})
	}
}
