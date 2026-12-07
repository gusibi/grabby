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
	tester := ui.NewTester(func(c *ui.Context) {
		a.refreshPage(c, dispatch)
		a.refreshSourceLogs(c, dispatch)
		a.View(c)
	}, 1180, 780)
	applyUntil := func(done func() bool, message string) {
		t.Helper()
		deadline := time.NewTimer(2 * time.Second)
		defer deadline.Stop()
		for !done() {
			select {
			case fn := <-updates:
				fn()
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
