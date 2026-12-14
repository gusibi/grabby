package sqlite

import (
	"database/sql"
	"fmt"
	"go-server/internal/domain/curation"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceP0Upgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	d, err := NewDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`DROP TABLE workspace_runs; DROP TABLE workspace_states;
 ALTER TABLE workspaces DROP COLUMN daily_at;
 INSERT INTO workspaces(id,name,goal,feed) VALUES(1,'P0','research','');
 INSERT INTO workspace_results(workspace_id,payload) VALUES(1,'{"Title":"Original","Draft":"keep"}');
 PRAGMA user_version=12;`)
	if err != nil {
		t.Fatal(err)
	}
	raw.Close()
	d, err = NewDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	list, err := d.Workspaces()
	if err != nil || len(list) != 1 || list[0].DailyAt != "" || list[0].Goal != "research" {
		t.Fatal("lost config", err)
	}
	results, err := d.WorkspaceResults(1)
	if err != nil || len(results) != 1 || results[0].Draft != "keep" {
		t.Fatal("lost draft", err)
	}
	runs, err := d.WorkspaceRuns(1, "")
	if err != nil || len(runs) != 0 {
		t.Fatal("unexpected history", err)
	}
}

func TestWorkspaceEditorialScope(t *testing.T) {
	d, err := NewDatabase(filepath.Join(t.TempDir(), "scope.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, name := range []string{"AI", "体育"} {
		if err = d.InsertSource(Source{ID: name, Name: name, Type: "rss", URL: "https://example.org/" + name, Schedule: "0 * * * *", Enabled: 1, Config: "{}", Category: name}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	add := func(src, title string, h int) int64 {
		stamp := now.Add(-time.Duration(h) * time.Hour)
		id, e := d.InsertScrapedItem(ScrapedItem{SourceID: src, Title: title, URL: "https://example.org/" + title, PublishedAt: &stamp, FetchedAt: stamp, Metadata: `{"tweet_id":"123","author":"demo","view_count":123,"transcript":"private"}`})
		if e != nil {
			t.Fatal(e)
		}
		return id
	}
	id := add("AI", "agent launch", 5)
	add("AI", "Claude 融资", 1)
	add("AI", "Claude old", 48)
	add("AI", "other", 2)
	for i := 0; i < 201; i++ {
		add("体育", fmt.Sprintf("Agent %d", i), 1)
	}
	w := curation.Workspace{Name: "daily", Goal: "test"}
	w.Brief.Accounts = "@demo"
	w.Brief.Include = "Agent,Claude"
	w.Brief.Exclude = "融资"
	w.Brief.Groups = []string{"AI", "最新工具"}
	w.Brief.Hours = 24
	w, err = d.SaveWorkspace(w)
	if err != nil {
		t.Fatal(err)
	}
	week, err := d.BenchmarkWeek(w.ID)
	if err != nil || len(week) != 2 {
		t.Fatal("week", len(week), err)
	}
	rows, err := d.WorkspaceMaterials(w.ID)
	if err != nil || len(rows) != 1 || rows[0].ID != id || strings.Contains(rows[0].Metadata, "private") || !strings.Contains(rows[0].Metadata, "demo") {
		t.Fatal("scope or metadata", len(rows), err)
	}

	// Direct source binding + suggested active source discovery + event key persistence.
	if err = d.InsertSource(Source{ID: "monid-reddit", Name: "Monid Reddit", Type: "monid", URL: "", Schedule: "0 * * * *", Enabled: 1, Config: "{}", Category: "Monid"}); err != nil {
		t.Fatal(err)
	}
	monidItemID := add("monid-reddit", "Agent workflow via Monid", 2)
	inc, sug, err := d.WorkspaceSources(w.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundAI := false
	for _, s := range inc {
		if s.ID == "AI" {
			foundAI = true
		}
		if s.ID == "monid-reddit" {
			t.Fatalf("monid-reddit should not be included yet: %+v", inc)
		}
	}
	if !foundAI {
		t.Fatalf("expected AI in included sources, got %+v", inc)
	}
	foundSuggested := false
	for _, s := range sug {
		if s.ID == "monid-reddit" && s.RecentItems == 1 {
			foundSuggested = true
		}
	}
	if !foundSuggested {
		t.Fatalf("expected monid-reddit in suggested sources, got %+v", sug)
	}
	// Adding monid-reddit directly to SourceIDs unions it with Groups.
	w.Brief.SourceIDs = []string{"monid-reddit"}
	w, err = d.SaveWorkspace(w)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.SaveTopicKeys(map[int64]curation.TopicKey{
		monidItemID: {Key: "agent-workflow:release", ParentKey: "agent-workflow"},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err = d.WorkspaceMaterials(w.ID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("expected union of group AI + direct source monid-reddit (2 items), got %d err=%v", len(rows), err)
	}
	foundKey := false
	for _, r := range rows {
		if r.ID == monidItemID && r.EventKey == "agent-workflow:release" && r.ParentKey == "agent-workflow" {
			foundKey = true
		}
	}
	if !foundKey {
		t.Fatalf("expected persisted event key on monid item, got %+v", rows)
	}
}

func TestRepeatedCollection(t *testing.T) {
	d, err := NewDatabase(filepath.Join(t.TempDir(), "obs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err = d.InsertSource(Source{ID: "x", Name: "x", Type: "rss", URL: "https://example.org/feed", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	it := ScrapedItem{SourceID: "x", Title: "original", URL: "https://x.com/demo", Content: "keep", Metadata: `{"view_count":123,"author":"alex","transcript":"secret"}`}
	id, err := d.InsertScrapedItem(it)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.db.Exec("UPDATE item_observations SET stamp=stamp-21600"); err != nil {
		t.Fatal(err)
	}
	it.Metadata = `{"view_count":345,"favorite_count":50}`
	it.Content = "replacement"
	if _, err = d.InsertScrapedItem(it); err != nil {
		t.Fatal(err)
	}
	saved, err := d.GetScrapedItem(id)
	if err != nil || saved.Content != "keep" || !strings.Contains(saved.Metadata, "alex") {
		t.Fatal("lost original", err)
	}
	list := []curation.Result{{Link: it.URL}, {Link: it.URL + "2"}}
	if err = d.AttachPublicationStats(list); err != nil || len(list[0].Captured) != 2 || list[0].Captured[0].Metrics.Views != 345 || len(list[1].Captured) != 0 {
		t.Fatal("wrong observation history", err, list)
	}
}

func TestWorkspaceCreators(t *testing.T) {
	d, err := NewDatabase(filepath.Join(t.TempDir(), "creators.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err = d.InsertSource(Source{ID: "x-feed", Name: "X", Type: "twitter", Category: "AI", URL: "https://x.com/home", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err = d.InsertSource(Source{ID: "yt-feed", Name: "YT", Type: "youtube", Category: "AI", URL: "https://www.youtube.com/@demo", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	w, err := d.SaveWorkspace(curation.Workspace{Name: "AI", Brief: curation.Brief{Accounts: "@karpathy"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range []ScrapedItem{
		{SourceID: "x-feed", Title: "t1", URL: "https://x.com/karpathy/status/1", Metadata: `{"author":"@karpathy","view_count":5000}`},
		{SourceID: "x-feed", Title: "t2", URL: "https://x.com/karpathy/status/2", Metadata: `{"author":"karpathy","view_count":12000}`},
		{SourceID: "yt-feed", Title: "v1", URL: "https://www.youtube.com/watch?v=abc", Metadata: `{"channel_id":"c1","channel":"Matt Pocock","view_count":8000}`},
	} {
		if _, err = d.InsertScrapedItem(it); err != nil {
			t.Fatal(err)
		}
	}
	creators, err := d.WorkspaceCreators(w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(creators) != 2 {
		t.Fatalf("expected 2 aggregated creators, got %+v", creators)
	}
	if creators[0].Author != "karpathy" || creators[0].Platform != "X" || creators[0].Posts != 2 || creators[0].PeakMetric != 12000 || !creators[0].Benchmark {
		t.Fatalf("unexpected first creator: %+v", creators[0])
	}
	if creators[1].Author != "Matt Pocock" || creators[1].Platform != "YouTube" || creators[1].Posts != 1 || creators[1].PeakMetric != 8000 || creators[1].Benchmark {
		t.Fatalf("unexpected second creator: %+v", creators[1])
	}
}
