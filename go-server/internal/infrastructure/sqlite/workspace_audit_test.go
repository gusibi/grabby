package sqlite

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
)

func TestWorkspaceSelectionAuditExplainsEachExclusionReason(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.InsertSource(Source{
		ID: "rss-ai", Name: "AI News RSS", Type: "rss", URL: "https://example.com/rss",
		Category: "AI", Schedule: "0 * * * *", Enabled: 1, Config: "{}",
	}); err != nil {
		t.Fatal(err)
	}

	ws, err := db.SaveWorkspace(curation.Workspace{
		Name: "AI Radar",
		Goal: "Track AI tools",
		Brief: curation.Brief{
			EditorialFilter: item.EditorialFilter{
				SourceIDs: []string{"rss-ai"},
				Include:   "AI, Claude, Agent",
				Exclude:   "spam, ad",
				Hours:     24,
			},
			Posts: 2,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	recent := now.Add(-2 * time.Hour)
	old := now.Add(-72 * time.Hour)

	// 1. Selected item
	selectedID, err := db.InsertScrapedItem(ScrapedItem{
		SourceID: "rss-ai", OriginSource: "AI News RSS", Title: "Claude Agent SDK launches",
		URL: "https://example.com/selected", Summary: "New agent tooling", Category: "article",
		PublishedAt: &recent,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Old item that was "updated" in the latest fetch run
	oldUpdatedID, err := db.InsertScrapedItem(ScrapedItem{
		SourceID: "rss-ai", OriginSource: "AI News RSS", Title: "AI benchmark from last week",
		URL: "https://example.com/old-updated", Summary: "Updated metrics", Category: "article",
		PublishedAt: &old,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3. Missing include keyword
	noKeywordID, err := db.InsertScrapedItem(ScrapedItem{
		SourceID: "rss-ai", OriginSource: "AI News RSS", Title: "Database indexing tips",
		URL: "https://example.com/no-keyword", Summary: "Postgres vacuum guide", Category: "article",
		PublishedAt: &recent,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 4. Matched exclude keyword
	excludedKwID, err := db.InsertScrapedItem(ScrapedItem{
		SourceID: "rss-ai", OriginSource: "AI News RSS", Title: "AI spam newsletter promo",
		URL: "https://example.com/excluded-kw", Summary: "Sponsored content", Category: "article",
		PublishedAt: &recent,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 5. Ignored item (matches rules but user ignored it)
	ignoredID, err := db.InsertScrapedItem(ScrapedItem{
		SourceID: "rss-ai", OriginSource: "AI News RSS", Title: "AI minor patch notes",
		URL: "https://example.com/ignored", Summary: "Small fix", Category: "article",
		PublishedAt: &recent,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.MarkWorkspaceTopic(ws.ID, curation.TopicUpdate{IDs: []int64{ignoredID}, State: "ignored"}); err != nil {
		t.Fatal(err)
	}

	// Record a latest fetch log with updated + skipped entries
	logID, err := db.InsertFetchLog(FetchLog{SourceID: "rss-ai", Status: "success", StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertFetchLogItem(source.FetchLogItem{
		LogID: logID, SourceID: "rss-ai", ItemID: oldUpdatedID,
		Title: "AI benchmark from last week", URL: "https://example.com/old-updated",
		Status: "updated",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertFetchLogItem(source.FetchLogItem{
		LogID: logID, SourceID: "rss-ai", ItemID: 0,
		Title: "Paywalled post", URL: "https://example.com/skipped",
		Status: "skipped", Reason: "empty content",
	}); err != nil {
		t.Fatal(err)
	}

	audit, err := db.WorkspaceSelectionAudit(ws.ID, now)
	if err != nil {
		t.Fatalf("WorkspaceSelectionAudit: %v", err)
	}

	if audit.SelectedCount != 1 {
		t.Fatalf("SelectedCount=%d want 1", audit.SelectedCount)
	}
	if audit.IgnoredCount != 1 {
		t.Fatalf("IgnoredCount=%d want 1", audit.IgnoredCount)
	}
	if audit.ExcludedCount != 4 {
		t.Fatalf("ExcludedCount=%d want 4 (old-updated, no-keyword, excluded-kw, skipped)", audit.ExcludedCount)
	}

	byURL := map[string]curation.SelectionAuditItem{}
	for _, it := range audit.Items {
		byURL[it.URL] = it
	}

	if it := byURL["https://example.com/selected"]; it.Status != "selected" || it.ItemID != selectedID {
		t.Fatalf("selected item mismatch: %+v", it)
	}
	if it := byURL["https://example.com/old-updated"]; it.ReasonCode != "outside_time_window" || !it.FromLatestRun || !strings.Contains(it.Reason, "仅更新") {
		t.Fatalf("old updated item mismatch: %+v", it)
	}
	if it := byURL["https://example.com/no-keyword"]; it.ReasonCode != "missing_include_keyword" || it.ItemID != noKeywordID {
		t.Fatalf("missing keyword item mismatch: %+v", it)
	}
	if it := byURL["https://example.com/excluded-kw"]; it.ReasonCode != "matched_exclude_keyword" || it.ItemID != excludedKwID {
		t.Fatalf("matched exclude item mismatch: %+v", it)
	}
	if it := byURL["https://example.com/skipped"]; it.ReasonCode != "fetch_skipped" || !strings.Contains(it.Reason, "empty content") {
		t.Fatalf("skipped item mismatch: %+v", it)
	}
	if it := byURL["https://example.com/ignored"]; it.Status != "ignored" || it.ReasonCode != "ignored" {
		t.Fatalf("ignored item mismatch: %+v", it)
	}
}
