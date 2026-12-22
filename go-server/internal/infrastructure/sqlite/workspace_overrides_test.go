package sqlite

import (
	"path/filepath"
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

func TestWorkspaceItemOverridesPersistAndExplainAudit(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "overrides.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertSource(Source{ID: "rss-ai", Name: "AI RSS", Type: "rss", URL: "https://example.com/rss", Category: "AI", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	ws, err := db.SaveWorkspace(curation.Workspace{Name: "AI Radar", Brief: curation.Brief{
		EditorialFilter: item.EditorialFilter{SourceIDs: []string{"rss-ai"}, Include: "AI", Hours: 24},
		Posts:           2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	recent := now.Add(-time.Hour)
	mk := func(title, slug string) int64 {
		id, err := db.InsertScrapedItem(ScrapedItem{SourceID: "rss-ai", Title: title, URL: "https://example.com/" + slug, PublishedAt: &recent})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	includedID := mk("AI agent launch", "included")
	excludedID := mk("Database indexing tips", "excluded")

	if err := db.SetWorkspaceItemOverride(ws.ID, excludedID, "include"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetWorkspaceItemOverride(ws.ID, includedID, "mute"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.WorkspaceMaterials(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != excludedID {
		t.Fatalf("expected only restored item in candidates, got %+v", rows)
	}
	audit, err := db.WorkspaceSelectionAudit(ws.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]curation.SelectionAuditItem{}
	for _, it := range audit.Items {
		byID[it.ItemID] = it
	}
	if it := byID[excludedID]; it.Status != "selected" || it.ReasonCode != "manual_restore" || it.Override != "include" {
		t.Fatalf("restored item audit mismatch: %+v", it)
	}
	if it := byID[includedID]; it.Status != "excluded" || it.ReasonCode != "muted" || it.Override != "mute" {
		t.Fatalf("muted item audit mismatch: %+v", it)
	}

	if err := db.SetWorkspaceItemOverride(ws.ID, excludedID, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetWorkspaceItemOverride(ws.ID, includedID, ""); err != nil {
		t.Fatal(err)
	}
	rows, err = db.WorkspaceMaterials(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != includedID {
		t.Fatalf("expected base candidates after clearing overrides, got %+v", rows)
	}
	audit, err = db.WorkspaceSelectionAudit(ws.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range audit.Items {
		if it.ItemID == excludedID && it.ReasonCode != "missing_include_keyword" {
			t.Fatalf("expected original exclusion reason after clear, got %+v", it)
		}
		if it.Override != "" {
			t.Fatalf("override should be cleared: %+v", it)
		}
	}
}

func TestWorkspaceTopicOverridesSplitAndMerge(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "topics.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertSource(Source{ID: "rss-ai", Name: "AI RSS", Type: "rss", URL: "https://example.com/rss", Category: "AI", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	ws, err := db.SaveWorkspace(curation.Workspace{Name: "AI Radar", Brief: curation.Brief{
		EditorialFilter: item.EditorialFilter{SourceIDs: []string{"rss-ai"}, Include: "AI", Hours: 168},
		Posts:           2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.Add(-100 * time.Hour)
	mk := func(slug string, at time.Time) int64 {
		id, err := db.InsertScrapedItem(ScrapedItem{SourceID: "rss-ai", Title: "AI Claude Agent SDK launch notes", URL: "https://example.com/" + slug, PublishedAt: &at})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := mk("a", old)
	b := mk("b", now)

	keys := func() (string, string) {
		rows, err := db.WorkspaceMaterials(ws.ID)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, row := range rows {
			got[row.ID] = row.EventKey
		}
		return got[a], got[b]
	}
	if ka, kb := keys(); ka != "" || kb != "" {
		t.Fatalf("expected no manual topic keys initially, got %q %q", ka, kb)
	}
	if err := db.SetWorkspaceTopicGroup(ws.ID, []int64{a, b}, "manual:merge:1"); err != nil {
		t.Fatal(err)
	}
	if ka, kb := keys(); ka != "manual:merge:1" || kb != "manual:merge:1" {
		t.Fatalf("expected shared merge key, got %q %q", ka, kb)
	}
	if err := db.SetWorkspaceTopicGroup(ws.ID, []int64{a}, "manual:split:a"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetWorkspaceTopicGroup(ws.ID, []int64{b}, ""); err != nil {
		t.Fatal(err)
	}
	if ka, kb := keys(); ka != "manual:split:a" || kb != "" {
		t.Fatalf("expected split key only on split item, got %q %q", ka, kb)
	}
	if err := db.SetWorkspaceTopicGroup(ws.ID, []int64{a, b}, ""); err != nil {
		t.Fatal(err)
	}
	if ka, kb := keys(); ka != "" || kb != "" {
		t.Fatalf("expected reset to clear manual keys, got %q %q", ka, kb)
	}
}

func TestWorkspaceSourcesLastSuccessAndErrorKind(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "sources.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertSource(Source{ID: "xhs", Name: "小红书", Type: "xiaohongshu", URL: "https://example.com", Category: "AI", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	ws, err := db.SaveWorkspace(curation.Workspace{Name: "AI Radar", Brief: curation.Brief{
		EditorialFilter: item.EditorialFilter{SourceIDs: []string{"xhs"}, Hours: 24},
		Posts:           2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	successAt := now.Add(-2 * time.Hour)
	if _, err := db.InsertFetchLog(FetchLog{SourceID: "xhs", Status: "success", StartedAt: successAt.Add(-time.Minute), FinishedAt: &successAt}); err != nil {
		t.Fatal(err)
	}
	errAt := now.Add(-time.Minute)
	if _, err := db.InsertFetchLog(FetchLog{SourceID: "xhs", Status: "error", StartedAt: errAt.Add(-time.Minute), FinishedAt: &errAt, ErrorMessage: "HTTP 401 unauthorized"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateSourceFetchStatus("xhs", "error", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateSourceHealth("xhs", "error", "HTTP 401 unauthorized"); err != nil {
		t.Fatal(err)
	}
	inc, _, err := db.WorkspaceSources(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(inc) != 1 {
		t.Fatalf("expected 1 included source, got %+v", inc)
	}
	st := inc[0]
	if st.ErrorKind != "auth" || st.LastError != "HTTP 401 unauthorized" {
		t.Fatalf("error classification mismatch: %+v", st)
	}
	if st.LastSuccessAt == nil || st.LastSuccessAt.Sub(successAt) > 2*time.Second || st.LastSuccessAt.Sub(successAt) < -2*time.Second {
		t.Fatalf("last success mismatch: got %v want %v", st.LastSuccessAt, successAt)
	}
}

func TestEditDraftKeepsOnlyRemainingSentenceRefs(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "drafts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ws, err := db.SaveWorkspace(curation.Workspace{Name: "AI Radar", Brief: curation.Brief{Posts: 1}})
	if err != nil {
		t.Fatal(err)
	}
	draft := curation.Result{
		Title:  "标题",
		Format: "post",
		Draft:  "第一句有来源。第二句需要核实。",
		SentenceRefs: []curation.SentenceRef{{
			Text: "第一句有来源。", Evidence: []curation.Evidence{{ID: 1, URL: "https://example.com/1"}},
		}, {
			Text: "第二句需要核实。", Unverified: true, Note: "待核实",
		}},
	}
	if err := db.SaveWorkspaceResult(ws.ID, &draft); err != nil {
		t.Fatal(err)
	}
	saved, err := db.EditDraft(ws.ID, curation.DraftEdit{
		ID: draft.ID, Revision: draft.Revision, Title: draft.Title,
		Draft: "第一句有来源。改写后的结尾。", Link: "",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.SentenceRefs) != 1 || saved.SentenceRefs[0].Text != "第一句有来源。" {
		t.Fatalf("expected stale sentence ref dropped, got %+v", saved.SentenceRefs)
	}
	cleared, err := db.EditDraft(ws.ID, curation.DraftEdit{
		ID: draft.ID, Revision: saved.Revision, Title: draft.Title,
		Draft: saved.Draft, Link: "", SentenceRefs: []curation.SentenceRef{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.SentenceRefs) != 0 {
		t.Fatalf("expected rewrite/clear to reset sentence refs, got %+v", cleared.SentenceRefs)
	}
}
