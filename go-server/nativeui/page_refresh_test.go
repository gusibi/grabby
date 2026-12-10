package nativeui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTodaySourceAlertOpensAffectedSources(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
	}{
		{name: "single source", count: 1},
		{name: "multiple sources", count: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fixtureApp()
			a.view = "today"
			a.sources = []Source{
				{ID: "affected", Name: "Shared name", URL: "https://example.com/affected", Type: "rss", Enabled: 1, HealthState: "warning"},
				{ID: "second", Name: "Second alert", Type: "rss", Enabled: 1, HealthState: "auth_expired"},
				{ID: "other", Name: "Shared name", URL: "https://example.com/other", Type: "rss", HealthState: "error"},
			}
			a.unhealthySources = a.sources[:tc.count]
			a.sourceFilterQuery = "old search"
			a.sourceFilterStatus = "paused"
			a.sourceFilterCategory = "old group"
			a.sourceFilterType = "api"

			tester := ui.NewTester(a.View, 1280, 840)
			tester.Frame()
			if tester.HasText("重试") != (tc.count == 1) {
				t.Fatal("the banner should offer retry only when it targets one source")
			}
			if err := tester.Click("查看异常源"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if a.view != "sources" || !tester.HasText("https://example.com/affected") ||
				tester.HasText("https://example.com/other") || tester.HasText("Second alert") != (tc.count == 2) {
				t.Fatalf("expected only affected sources after navigation, got %q", tester.Texts())
			}
			if !tester.HasText("订阅源有异常") || !tester.HasText("立即抓取") || !tester.HasText("日志") {
				t.Fatalf("missing health status or source actions: %q", tester.Texts())
			}
			if err := tester.Click("清除筛选"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if !tester.HasText("https://example.com/other") {
				t.Fatal("clearing the filter did not restore the full source list")
			}
		})
	}
}

func TestSourceSearchUpdatesResultsAndKeepsFocus(t *testing.T) {
	a := fixtureApp()
	a.view = "sources"
	a.sources = []Source{
		{ID: "apple", Name: "Apple News", URL: "https://example.com/apple", Type: "rss", Enabled: 1},
		{ID: "apricot", Name: "Apricot News", URL: "https://example.com/apricot", Type: "rss", Enabled: 1},
	}
	tester := ui.NewTester(a.View, 1280, 840)
	tester.Frame()
	if err := tester.Focus("搜索"); err != nil {
		t.Fatal(err)
	}
	tester.Type("ap")
	tester.Type("ple")
	if !tester.Focused("搜索") || !tester.HasText("Apple News") || tester.HasText("Apricot News") {
		t.Fatalf("typing should filter results and keep focus, got %q", tester.Texts())
	}
	if err := tester.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	if a.sourceFilterQuery != "" || !tester.HasText("Apricot News") {
		t.Fatalf("clearing the search should show both sources, got %q", tester.Texts())
	}
}

func TestSourcePageAndOpenLogsRefreshInPlace(t *testing.T) {
	var revision atomic.Int32
	var failSources atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open/api/health":
			_ = json.NewEncoder(w).Encode(Health{Status: "ok"})
		case "/api/sources":
			if failSources.Load() {
				http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode([]Source{{ID: "example", Enabled: 1, Name: "Fixture", HealthState: map[bool]string{false: "ok", true: "auth_expired"}[revision.Load() == 1]}})
		case "/api/logs":
			_ = json.NewEncoder(w).Encode([]FetchLog{{ID: int64(revision.Load()) + 1}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	a := fixtureApp()
	a.client = NewClient(server.URL)
	a.view, a.loadedView = "sources", "sources"
	a.openSourceLogs(Source{ID: "example", Name: "Fixture"})
	updates := make(chan func(), 4)
	dispatch := func(fn func()) { updates <- fn }
	tester := ui.NewTester(func() {
		a.refreshPage(dispatch)
		a.refreshSourceLogs(dispatch)
		a.View()
	}, 1180, 780)
	applyUntil := func(done func() bool, message string) {
		t.Helper()
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for !done() {
			select {
			case fn := <-updates:
				fn()
				a.invalidateView()
				tester.Frame()
			case <-deadline.C:
				t.Fatal(message)
			}
		}
	}
	tester.Frame()
	applyUntil(func() bool {
		return len(a.sources) == 1 && a.sources[0].HealthState == "ok" &&
			len(a.sourceLogs) == 1 && a.sourceLogs[0].ID == 1
	}, "initial source or log snapshot was missing")

	revision.Store(1)
	tester.Advance(pageRefreshInterval)
	applyUntil(func() bool {
		return a.view == "sources" && a.sources[0].HealthState == "auth_expired" && a.sourceLogs[0].ID == 2
	}, "source or log state failed to update without navigation")

	revision.Store(2)
	a.refreshAfterFetch()
	tester.Frame()
	applyUntil(func() bool {
		return a.sources[0].HealthState == "ok" && a.sourceLogs[0].ID == 3
	}, "completed fetch did not trigger an immediate source and log refresh")

	failSources.Store(true)
	tester.Advance(pageRefreshInterval)
	applyUntil(func() bool {
		return a.errText != "" && a.sources[0].HealthState == "ok"
	}, "failed refresh did not preserve the previous snapshot and show an error")
}
