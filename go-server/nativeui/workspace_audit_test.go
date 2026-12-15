package nativeui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"go-server/internal/application/workspace"
	"go-server/internal/domain/curation"
)

func TestWorkspaceSelectionAuditPageRendersReasonsAndNavigatesFromCollectLog(t *testing.T) {
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	auditPayload := curation.SelectionAudit{
		WorkspaceID:   1,
		GeneratedAt:   now,
		Hours:         24,
		Include:       "AI, Agent",
		BoundSources:  7,
		TotalChecked:  2,
		SelectedCount: 1,
		ExcludedCount: 1,
		ReasonCounts: []curation.SelectionReasonCount{
			{Code: "outside_time_window", Label: "超出时间窗口", Count: 1},
			{Code: "selected", Label: "已入选", Count: 1},
		},
		Items: []curation.SelectionAuditItem{
			{
				ItemID:        101,
				SourceID:      "rss-1",
				SourceName:    "AIHOT",
				Title:         "Older updated story",
				URL:           "https://example.com/old",
				PublishedAt:   &old,
				FetchStatus:   "updated",
				Status:        "excluded",
				ReasonCode:    "outside_time_window",
				Reason:        "本次仅更新了已有条目的数据，但原发布时间超出当前 24 小时时间窗口",
				FromLatestRun: true,
			},
			{
				ItemID:      102,
				SourceID:    "rss-1",
				SourceName:  "AIHOT",
				Title:       "Fresh AI Agent launch",
				URL:         "https://example.com/fresh",
				PublishedAt: &now,
				Status:      "selected",
				ReasonCode:  "selected",
				Reason:      "已入选当前工作台素材池",
			},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/workspaces/1/selection-audit" {
			_ = json.NewEncoder(w).Encode(auditPayload)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	a := fixtureApp()
	var postMu sync.Mutex
	var pendingPosts []func()
	a.postFn = func(fn func()) {
		postMu.Lock()
		pendingPosts = append(pendingPosts, fn)
		postMu.Unlock()
	}
	drainPosts := func() {
		postMu.Lock()
		batch := pendingPosts
		pendingPosts = nil
		postMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
	a.client = NewClient(srv.URL)
	a.reader.Open = false
	a.view = "workspace"
	w := curation.Workspace{ID: 1, Name: "AI 工具雷达", Goal: "发现 AI 工具热点"}
	a.desk = workspaceState{
		active:   w,
		list:     []curation.Workspace{w},
		setupTab: "ops",
		activity: workspace.ActivitySnapshot{
			History: []workspace.TaskRecord{
				{
					ID:        1,
					Kind:      "collect",
					Title:     "工作台搜集",
					Running:   false,
					StartedAt: now,
					Summary:   "搜集完成：7 个数据源 · 新增 0 条 · 更新 17 条 · 当前入选 1 条",
				},
			},
		},
	}

	tester := ui.NewTester(a.View, 1280, 820)
	tester.Frame()

	if !tester.HasText(tr("Why not selected?")) {
		t.Fatalf("expected %q button on collect task record", tr("Why not selected?"))
	}
	if err := tester.Click(tr("Why not selected?")); err != nil {
		t.Fatalf("click Why not selected?: %v", err)
	}

	// Wait for async selection-audit fetch to finish.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosts()
		tester.Frame()
		if a.desk.audit != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.desk.currentTab() != "audit" {
		t.Fatalf("tab=%q want audit", a.desk.currentTab())
	}
	if a.desk.audit == nil {
		t.Fatal("expected audit payload to load")
	}
	tester.Frame()
	if !tester.HasText("Older updated story") || !tester.HasText("本次仅更新了已有条目的数据，但原发布时间超出当前 24 小时时间窗口") {
		t.Fatal("expected excluded item and its reason to render on audit page")
	}
}

func TestLibraryFetchAllButtonPullsEnabledSources(t *testing.T) {
	var mu sync.Mutex
	var triggered []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/sources":
			_ = json.NewEncoder(w).Encode([]Source{
				{ID: "rss-1", Name: "Feed 1", Type: "rss", Enabled: 1},
				{ID: "rss-2", Name: "Feed 2", Type: "rss", Enabled: 0},
				{ID: "rss-3", Name: "Feed 3", Type: "rss", Enabled: 1},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/sources/") && strings.HasSuffix(r.URL.Path, "/run"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/sources/"), "/run")
			mu.Lock()
			triggered = append(triggered, id)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(SourceRunResult{
				Success:      true,
				ItemsAdded:   2,
				ItemsUpdated: 1,
				Status:       "success",
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer srv.Close()

	a := fixtureApp()
	var postMu sync.Mutex
	var pendingPosts []func()
	a.postFn = func(fn func()) {
		postMu.Lock()
		pendingPosts = append(pendingPosts, fn)
		postMu.Unlock()
	}
	drainPosts := func() {
		postMu.Lock()
		batch := pendingPosts
		pendingPosts = nil
		postMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
	a.client = NewClient(srv.URL)
	a.reader.Open = false
	a.view = "library"
	a.loadedView = "library"
	a.sources = nil // verify it fetches fresh sources even if sources view was never visited

	tester := ui.NewTester(a.View, 1280, 820)
	tester.Frame()

	if !tester.HasText(tr("Fetch all")) {
		t.Fatalf("expected %q button in library header", tr("Fetch all"))
	}
	if err := tester.Click(tr("Fetch all")); err != nil {
		t.Fatalf("click Fetch all: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosts()
		tester.Frame()
		if !a.fetchingAllSources {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.fetchingAllSources {
		t.Fatal("fetchingAllSources did not complete in time")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(triggered) != 2 {
		t.Fatalf("triggered=%v want 2 enabled sources", triggered)
	}
}

func TestSubscriptionFetchCurrentSourceButtonPullsSelectedSource(t *testing.T) {
	var mu sync.Mutex
	var triggered []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/sources":
			_ = json.NewEncoder(w).Encode([]Source{
				{ID: "rss-1", Name: "Feed 1", Type: "rss", Enabled: 1},
				{ID: "rss-2", Name: "Feed 2", Type: "rss", Enabled: 1},
			})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/sources/") && strings.HasSuffix(r.URL.Path, "/run"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/sources/"), "/run")
			mu.Lock()
			triggered = append(triggered, id)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(SourceRunResult{
				Success:      true,
				ItemsAdded:   3,
				ItemsUpdated: 0,
				Status:       "success",
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer srv.Close()

	a := fixtureApp()
	var postMu sync.Mutex
	var pendingPosts []func()
	a.postFn = func(fn func()) {
		postMu.Lock()
		pendingPosts = append(pendingPosts, fn)
		postMu.Unlock()
	}
	drainPosts := func() {
		postMu.Lock()
		batch := pendingPosts
		pendingPosts = nil
		postMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
	a.client = NewClient(srv.URL)
	a.reader.Open = false
	a.view = "subscriptions"
	a.loadedView = "subscriptions"
	a.filters["subscriptions"].SourceID = "rss-2"
	a.sources = []Source{
		{ID: "rss-1", Name: "Feed 1", Type: "rss", Enabled: 1},
		{ID: "rss-2", Name: "Feed 2", Type: "rss", Enabled: 1},
	}

	tester := ui.NewTester(a.View, 1280, 820)
	tester.Frame()

	if !tester.HasText(tr("Fetch current source")) {
		t.Fatalf("expected %q button in subscription header", tr("Fetch current source"))
	}
	if !tester.HasText(tr("Fetch all")) {
		t.Fatalf("expected %q button in subscription header", tr("Fetch all"))
	}
	if err := tester.Click(tr("Fetch current source")); err != nil {
		t.Fatalf("click Fetch current source: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosts()
		tester.Frame()
		mu.Lock()
		count := len(triggered)
		mu.Unlock()
		if count == 1 && a.fetchingSourceID == "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.fetchingSourceID != "" {
		t.Fatal("single-source fetch did not complete in time")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(triggered) != 1 || triggered[0] != "rss-2" {
		t.Fatalf("triggered=%v want [rss-2]", triggered)
	}
}

func TestSelectionAuditReaderCanCloseWithoutListNavigation(t *testing.T) {
	now := time.Now()
	auditPayload := curation.SelectionAudit{
		WorkspaceID:   1,
		GeneratedAt:   now,
		Hours:         24,
		BoundSources:  1,
		TotalChecked:  1,
		ExcludedCount: 1,
		Items: []curation.SelectionAuditItem{{
			ItemID:      101,
			SourceID:    "rss-1",
			SourceName:  "AIHOT",
			Title:       "Excluded story",
			URL:         "https://example.com/old",
			PublishedAt: &now,
			Status:      "excluded",
			ReasonCode:  "outside_time_window",
			Reason:      "本次仅更新了已有条目的数据",
		}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/workspaces/1/selection-audit":
			_ = json.NewEncoder(w).Encode(auditPayload)
		case "/api/items/101":
			_ = json.NewEncoder(w).Encode(ItemDetail{Item: Item{ID: 101, Title: "Excluded story", URL: "https://example.com/old"}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer srv.Close()

	a := fixtureApp()
	var postMu sync.Mutex
	var pendingPosts []func()
	a.postFn = func(fn func()) {
		postMu.Lock()
		pendingPosts = append(pendingPosts, fn)
		postMu.Unlock()
	}
	drainPosts := func() {
		postMu.Lock()
		batch := pendingPosts
		pendingPosts = nil
		postMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
	a.client = NewClient(srv.URL)
	a.reader.Open = false
	a.view = "workspace"
	w := curation.Workspace{ID: 1, Name: "AI 工具雷达"}
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, setupTab: "audit"}

	tester := ui.NewTester(a.View, 1280, 820)
	tester.Frame()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosts()
		tester.Frame()
		if a.desk.audit != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.desk.audit == nil {
		t.Fatal("expected audit payload to load")
	}
	if err := tester.Click("Excluded story"); err != nil {
		t.Fatalf("click audit item title: %v", err)
	}
	if !a.reader.Open {
		t.Fatal("expected clicking an audit item to open the reader")
	}
	tester.Frame()
	if !tester.HasText(tr("Close")) {
		t.Fatalf("expected %q button in reader toolbar when the view has no list navigation", tr("Close"))
	}
	if err := tester.Click(tr("Close")); err != nil {
		t.Fatalf("click Close: %v", err)
	}
	if a.reader.Open {
		t.Fatal("expected Close to dismiss the reader")
	}
}
