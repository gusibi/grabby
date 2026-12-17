package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSubscriptionHeaderOpensFetchLogForCurrentSource(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "subscriptions"
	a.loadedView = "subscriptions"
	a.filters["subscriptions"].SourceID = "feed"

	tester := ui.NewTester(a.View, 1280, 820)
	tester.Frame()
	if !tester.HasText(tr("Fetch log")) {
		t.Fatalf("expected %q button in subscription filter bar", tr("Fetch log"))
	}
	if err := tester.Click(tr("Fetch log")); err != nil {
		t.Fatalf("click Fetch log: %v", err)
	}
	tester.Frame()
	if !a.sourceLogOpen || a.sourceLogsID != "feed" {
		t.Fatalf("fetch log dialog state: open=%v id=%q", a.sourceLogOpen, a.sourceLogsID)
	}
	if a.sourceLogTitle != "Grabby Feed" {
		t.Fatalf("fetch log title = %q, want Grabby Feed", a.sourceLogTitle)
	}
}

func TestSubscriptionHeaderFetchLogFallsBackToAllSources(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "subscriptions"
	a.loadedView = "subscriptions"
	a.filters["subscriptions"].SourceID = ""

	tester := ui.NewTester(a.View, 1280, 820)
	tester.Frame()
	if err := tester.Click(tr("Fetch log")); err != nil {
		t.Fatalf("click Fetch log: %v", err)
	}
	tester.Frame()
	if !a.sourceLogOpen || a.sourceLogsID != allSourcesLogID {
		t.Fatalf("all-sources fetch log state: open=%v id=%q", a.sourceLogOpen, a.sourceLogsID)
	}
}
