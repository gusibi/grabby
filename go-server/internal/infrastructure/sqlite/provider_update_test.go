package sqlite

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestUpsertProviderItemUpdatesContentAndMergesMetadata(t *testing.T) {
	db := newTestDB(t)
	if err := db.InsertSource(Source{ID: "src-a", Name: "A", Type: "plugin", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatalf("InsertSource: %v", err)
	}
	if err := db.InsertSource(Source{ID: "src-b", Name: "B", Type: "plugin", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatalf("InsertSource B: %v", err)
	}
	pub := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	id, created, updated, err := db.UpsertProviderItem(ScrapedItem{
		SourceID:    "src-a",
		Title:       "午间部分数据",
		URL:         "https://example.com/stock/600519",
		Summary:     "午间摘要",
		Content:     "午间数据：价格 1500",
		Category:    "finance",
		PublishedAt: &pub,
		Metadata:    `{"likes":"10","keep":"yes","remove_me":1}`,
	}, true)
	if err != nil || !created || updated || id == 0 {
		t.Fatalf("first upsert: id=%d created=%v updated=%v err=%v", id, created, updated, err)
	}

	// A shorter, newer payload must replace text, merge metadata (overwrite,
	// delete via null, keep untouched keys) and update published_at.
	newer := pub.Add(30 * time.Minute)
	id2, created2, updated2, err := db.UpsertProviderItem(ScrapedItem{
		SourceID:    "src-a",
		Title:       "收盘全量数据",
		URL:         "https://example.com/stock/600519",
		Summary:     "收盘摘要",
		Content:     "收盘：1508",
		Category:    "finance",
		PublishedAt: &newer,
		Metadata:    `{"likes":"20","keep":"","new_field":true,"remove_me":null}`,
	}, true)
	if err != nil || id2 != id || created2 || !updated2 {
		t.Fatalf("update: id=%d created=%v updated=%v err=%v", id2, created2, updated2, err)
	}
	stored, err := db.GetScrapedItemFullByURL("https://example.com/stock/600519")
	if err != nil || stored == nil {
		t.Fatalf("get stored: %v", err)
	}
	if stored.Title != "收盘全量数据" || stored.Content != "收盘：1508" || stored.Summary != "收盘摘要" {
		t.Fatalf("text not updated: %+v", stored)
	}
	if stored.PublishedAt == nil || !stored.PublishedAt.Equal(newer) {
		t.Fatalf("published_at not updated: %v", stored.PublishedAt)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(stored.Metadata), &meta); err != nil {
		t.Fatalf("metadata invalid: %v (%s)", err, stored.Metadata)
	}
	if meta["likes"] != "20" || meta["keep"] != "yes" || meta["new_field"] != true {
		t.Fatalf("metadata merge wrong: %v", meta)
	}
	if _, exists := meta["remove_me"]; exists {
		t.Fatalf("null metadata key should be removed: %v", meta)
	}

	// Reapplying identical data is a no-op.
	_, created3, updated3, err := db.UpsertProviderItem(ScrapedItem{
		SourceID:    "src-a",
		Title:       "收盘全量数据",
		URL:         "https://example.com/stock/600519",
		Summary:     "收盘摘要",
		Content:     "收盘：1508",
		Category:    "finance",
		PublishedAt: &newer,
		Metadata:    `{"likes":"20","new_field":true}`,
	}, true)
	if err != nil || created3 || updated3 {
		t.Fatalf("idempotent upsert: created=%v updated=%v err=%v", created3, updated3, err)
	}

	// action "update" does not create missing URLs.
	missingID, created4, updated4, err := db.UpsertProviderItem(ScrapedItem{
		SourceID: "src-a",
		URL:      "https://example.com/missing",
		Metadata: `{"likes":"1"}`,
	}, false)
	if err != nil || missingID != 0 || created4 || updated4 {
		t.Fatalf("update missing should be no-op: id=%d created=%v updated=%v err=%v", missingID, created4, updated4, err)
	}

	// Delete is source-scoped.
	if _, deleted, err := db.DeleteScrapedItemByURLForSource("src-b", stored.URL); err != nil || deleted {
		t.Fatalf("other source must not delete: deleted=%v err=%v", deleted, err)
	}
	deletedID, deleted, err := db.DeleteScrapedItemByURLForSource("src-a", stored.URL)
	if err != nil || !deleted || deletedID != id {
		t.Fatalf("delete failed: id=%d deleted=%v err=%v", deletedID, deleted, err)
	}
	after, err := db.GetScrapedItemFullByURL(stored.URL)
	if err != nil || after != nil {
		t.Fatalf("item still present: %+v err=%v", after, err)
	}
	var obsCount int
	if err := db.db.QueryRow("SELECT COUNT(*) FROM item_observations WHERE item_id = ?", id).Scan(&obsCount); err != nil {
		t.Fatalf("count observations: %v", err)
	}
	if obsCount != 0 {
		t.Fatalf("observations should be deleted with item, got %d", obsCount)
	}
	if !strings.Contains(stored.Metadata, "new_field") {
		t.Fatalf("sanity check metadata: %s", stored.Metadata)
	}
}
