package httpiface

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
	"go-server/internal/infrastructure/sqlite"
)

func TestWorkspaceOverrideAndTopicGroupEndpoints(t *testing.T) {
	db, err := sqlite.NewDatabase(filepath.Join(t.TempDir(), "workspace-api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertSource(sqlite.Source{ID: "rss-ai", Name: "AI RSS", Type: "rss", URL: "https://example.com/rss", Category: "AI", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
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
	insert := func(title, slug string) int64 {
		id, err := db.InsertScrapedItem(sqlite.ScrapedItem{SourceID: "rss-ai", Title: title, URL: "https://example.com/" + slug, PublishedAt: &recent})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	includedID := insert("AI agent launch", "included")
	excludedID := insert("Database indexing tips", "excluded")
	srv, _ := newE2ERouter(t, db)
	defer srv.Close()

	code := e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/items/override", srv.URL, ws.ID), map[string]any{
		"item_id": excludedID, "action": "include",
	}, nil)
	if code != http.StatusNoContent {
		t.Fatalf("override include status = %d", code)
	}
	var board curation.WorkspaceBoard
	e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/run?view=1", srv.URL, ws.ID), nil, &board)
	foundRestored := false
	for _, it := range board.Items {
		if it.ID == excludedID {
			foundRestored = true
		}
	}
	if !foundRestored {
		t.Fatalf("restored item missing from board: %+v", board.Items)
	}

	code = e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/items/override", srv.URL, ws.ID), map[string]any{
		"item_id": includedID, "action": "mute",
	}, nil)
	if code != http.StatusNoContent {
		t.Fatalf("override mute status = %d", code)
	}
	code = e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/items/override", srv.URL, ws.ID), map[string]any{
		"item_id": includedID, "action": "bogus",
	}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid override status = %d, want 400", code)
	}
	e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/run?view=1", srv.URL, ws.ID), nil, &board)
	for _, it := range board.Items {
		if it.ID == includedID {
			t.Fatalf("muted item still present in board")
		}
	}
	if code := e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/items/override", srv.URL, ws.ID), map[string]any{
		"item_id": includedID, "action": "clear",
	}, nil); code != http.StatusNoContent {
		t.Fatalf("override clear status = %d", code)
	}

	code = e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/topics/group", srv.URL, ws.ID), map[string]any{
		"action": "merge", "item_ids": []int64{includedID, excludedID},
	}, &board)
	if code != http.StatusOK {
		t.Fatalf("merge status = %d", code)
	}
	keys := map[int64]string{}
	for _, it := range board.Items {
		keys[it.ID] = it.EventKey
	}
	if keys[includedID] != fmt.Sprintf("manual:merge:%d", includedID) || keys[excludedID] != keys[includedID] {
		t.Fatalf("merged event keys mismatch: %+v", keys)
	}
	code = e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/topics/group", srv.URL, ws.ID), map[string]any{
		"action": "split", "item_ids": []int64{includedID},
	}, &board)
	if code != http.StatusOK {
		t.Fatalf("split status = %d", code)
	}
	for _, it := range board.Items {
		if it.ID == includedID && it.EventKey != fmt.Sprintf("manual:split:%d", includedID) {
			t.Fatalf("split key mismatch: %+v", it)
		}
	}
	if code := e2eJSON(t, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%d/topics/group", srv.URL, ws.ID), map[string]any{
		"action": "split", "item_ids": []int64{includedID, excludedID},
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid split status = %d, want 400", code)
	}
}

func TestWorkspaceCardsPageRendersCleanerAndPreflight(t *testing.T) {
	db, err := sqlite.NewDatabase(filepath.Join(t.TempDir(), "cards-api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ws, err := db.SaveWorkspace(curation.Workspace{Name: "AI Radar", Brief: curation.Brief{Posts: 1}})
	if err != nil {
		t.Fatal(err)
	}
	draft := curation.Result{
		Title:    "卡片标题",
		Platform: "小红书",
		Format:   "post",
		Draft:    "**第一张卡片**\n\n- 要点一\n- 要点二\n\n\n![img](https://example.com/a.png)",
		Created:  time.Now(),
	}
	if err := db.SaveWorkspaceResult(ws.ID, &draft); err != nil {
		t.Fatal(err)
	}
	srv, _ := newE2ERouter(t, db)
	defer srv.Close()
	resp, err := http.Get(fmt.Sprintf("%s/api/workspaces/%d/drafts/%d/cards", srv.URL, ws.ID, draft.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cards page status = %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)
	for _, want := range []string{"cleanCardText", "fitText", "preflightExport", "文字过多，导出会截断"} {
		if !strings.Contains(page, want) {
			t.Fatalf("cards page missing %q", want)
		}
	}
}
