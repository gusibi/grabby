package scraping

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

type actionMockProvider struct {
	items []item.ScrapedItem
}

func (p *actionMockProvider) Descriptor() ingestion.ProviderDescriptor {
	return ingestion.ProviderDescriptor{Type: "action_mock", Name: "Action Mock", DefaultCategory: "finance"}
}
func (p *actionMockProvider) ValidateConfig(_ json.RawMessage) error { return nil }
func (p *actionMockProvider) Fetch(_ context.Context, _ ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	return &ingestion.FetchResult{Items: p.items}, nil
}

func TestProviderWriteActionsUpdateAndDelete(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)
	prov := &actionMockProvider{}
	if err := s.RegisterProvider(prov); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}
	src := source.Source{ID: "src-actions", Name: "A 股数据", Type: "action_mock", Category: "FIN", Config: "{}", Schedule: "0 * * * *", Enabled: 1}
	insertTestSource(t, db, src)

	prov.items = []item.ScrapedItem{{
		Title:    "贵州茅台 午间",
		URL:      "https://example.com/stock/600519",
		Summary:  "午间部分数据",
		Content:  "价格 1500，午间快照",
		Category: "finance",
		Metadata: `{"price":"1500","likes":"10"}`,
		Action:   "upsert",
	}}
	if _, err := scrapeFresh(t, db, s, src.ID, "manual"); err != nil {
		t.Fatalf("first run: %v", err)
	}
	log := latestFetchLog(t, db, src.ID)
	if log.ItemsAdded != 1 || log.ItemsUpdated != 0 {
		t.Fatalf("first log: %+v", log)
	}
	stored, err := db.GetScrapedItemFullByURL(prov.items[0].URL)
	if err != nil || stored == nil {
		t.Fatalf("first stored: %v", err)
	}
	if stored.PublishedAt != nil {
		t.Fatalf("plugin item without publish time must not be stamped now: %v", stored.PublishedAt)
	}
	firstID := stored.ID

	prov.items = []item.ScrapedItem{{
		Title:    "贵州茅台 收盘",
		URL:      "https://example.com/stock/600519",
		Summary:  "收盘全量数据",
		Content:  "价格 1508，收盘快照",
		Category: "finance",
		Metadata: `{"price":"1508","likes":"20","collected_count":5}`,
		Action:   "upsert",
	}}
	if _, err := scrapeFresh(t, db, s, src.ID, "manual"); err != nil {
		t.Fatalf("second run: %v", err)
	}
	log = latestFetchLog(t, db, src.ID)
	if log.ItemsAdded != 0 || log.ItemsUpdated != 1 || log.Status != "success" {
		t.Fatalf("second log: %+v", log)
	}
	stored, err = db.GetScrapedItemFullByURL(prov.items[0].URL)
	if err != nil || stored == nil || stored.ID != firstID {
		t.Fatalf("second stored: %+v err=%v", stored, err)
	}
	if stored.Title != "贵州茅台 收盘" || !strings.Contains(stored.Content, "1508") {
		t.Fatalf("content not updated: %+v", stored)
	}
	if !strings.Contains(stored.Metadata, `"price":"1508"`) || !strings.Contains(stored.Metadata, `"likes":"20"`) || !strings.Contains(stored.Metadata, `"collected_count":5`) {
		t.Fatalf("metadata not merged: %s", stored.Metadata)
	}
	entries, _ := db.GetFetchLogItems(log.ID)
	if len(entries) != 1 || entries[0].Status != "updated" {
		t.Fatalf("expected updated log item, got %+v", entries)
	}

	// Metadata-only partial update with action update.
	prov.items = []item.ScrapedItem{{
		URL:      "https://example.com/stock/600519",
		Metadata: `{"likes":"25"}`,
		Action:   "update",
	}}
	if _, err := scrapeFresh(t, db, s, src.ID, "manual"); err != nil {
		t.Fatalf("update run: %v", err)
	}
	stored, _ = db.GetScrapedItemFullByURL(prov.items[0].URL)
	if stored == nil || !strings.Contains(stored.Content, "1508") || !strings.Contains(stored.Metadata, `"likes":"25"`) || !strings.Contains(stored.Metadata, `"price":"1508"`) {
		t.Fatalf("metadata-only update disturbed content/other metadata: %+v", stored)
	}

	// action update for a missing URL is skipped.
	prov.items = []item.ScrapedItem{{
		URL:      "https://example.com/stock/missing",
		Metadata: `{"likes":"1"}`,
		Action:   "update",
	}}
	if _, err := scrapeFresh(t, db, s, src.ID, "manual"); err != nil {
		t.Fatalf("missing update run: %v", err)
	}
	if it, _ := db.GetScrapedItemFullByURL("https://example.com/stock/missing"); it != nil {
		t.Fatalf("action update must not create missing item: %+v", it)
	}

	// Delete removes an existing item owned by the source.
	prov.items = []item.ScrapedItem{{
		URL:    "https://example.com/stock/600519",
		Action: "delete",
	}}
	if _, err := scrapeFresh(t, db, s, src.ID, "manual"); err != nil {
		t.Fatalf("delete run: %v", err)
	}
	if it, _ := db.GetScrapedItemFullByURL("https://example.com/stock/600519"); it != nil {
		t.Fatalf("deleted item still present: %+v", it)
	}
	log = latestFetchLog(t, db, src.ID)
	if log.Status != "success" || log.ItemsUpdated != 1 {
		t.Fatalf("delete log: %+v", log)
	}
	entries, _ = db.GetFetchLogItems(log.ID)
	if len(entries) != 1 || entries[0].Status != "deleted" {
		t.Fatalf("expected deleted log item, got %+v", entries)
	}
}
