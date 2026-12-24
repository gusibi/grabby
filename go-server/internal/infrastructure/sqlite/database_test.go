package sqlite

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDatabase_CRUD(t *testing.T) {
	// Initialize in-memory database
	db, err := NewDatabase(":memory:")
	if err != nil {
		t.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	// Check if default seeds were inserted
	sources, err := db.GetSources()
	if err != nil {
		t.Fatalf("Failed to get sources: %v", err)
	}
	if len(sources) != 15 {
		t.Errorf("Expected 15 seeded sources, got %d", len(sources))
	}

	// Test InsertSource
	newSrc := Source{
		ID:              "test-source",
		Name:            "Test Source",
		Type:            "rss",
		URL:             "https://example.com/rss",
		Schedule:        "*/5 * * * *",
		Enabled:         1,
		DefaultCategory: "article",
		Config:          "{}",
	}
	if err := db.InsertSource(newSrc); err != nil {
		t.Fatalf("Failed to insert source: %v", err)
	}

	// Test GetSource
	src, err := db.GetSource("test-source")
	if err != nil {
		t.Fatalf("Failed to get source: %v", err)
	}
	if src == nil || src.Name != "Test Source" {
		t.Errorf("Got unexpected source: %+v", src)
	}

	// Test UpdateSource
	src.Name = "Updated Source Name"
	if err := db.UpdateSource(*src); err != nil {
		t.Fatalf("Failed to update source: %v", err)
	}
	src, _ = db.GetSource("test-source")
	if src.Name != "Updated Source Name" {
		t.Errorf("Source update did not persist: %s", src.Name)
	}

	// Test ToggleSource
	if err := db.ToggleSource("test-source", 0); err != nil {
		t.Fatalf("Failed to toggle source: %v", err)
	}
	src, _ = db.GetSource("test-source")
	if src.Enabled != 0 {
		t.Errorf("Expected enabled = 0, got %d", src.Enabled)
	}

	// Test ScrapedItem Insertion
	pubAt := time.Now().Add(-1 * time.Hour)
	item := ScrapedItem{
		SourceID:     "test-source",
		OriginSource: "example.com",
		Title:        "Test Article Title",
		URL:          "https://example.com/test-article",
		Summary:      "This is a summary",
		Content:      "This is full content",
		Category:     "article",
		PublishedAt:  &pubAt,
	}

	rows, err := db.InsertScrapedItem(item)
	if err != nil {
		t.Fatalf("Failed to insert item: %v", err)
	}
	if rows != 1 {
		t.Errorf("Expected 1 row affected, got %d", rows)
	}

	// Test unique constraint (INSERT OR IGNORE)
	rows, err = db.InsertScrapedItem(item)
	if err != nil {
		t.Fatalf("Failed to insert duplicate item: %v", err)
	}
	if rows != 0 {
		t.Errorf("Expected 0 rows affected for duplicate URL, got %d", rows)
	}

	// Test GetScrapedItems
	items, cursor, err := db.GetScrapedItems(ItemsFilter{Limit: 10})
	if err != nil {
		t.Fatalf("Failed to get items: %v", err)
	}
	if len(items) != 1 {
		t.Errorf("Expected 1 item, got %d", len(items))
	}
	if items[0].Title != "Test Article Title" {
		t.Errorf("Unexpected item title: %s", items[0].Title)
	}
	if cursor != "" {
		t.Errorf("Expected empty next page cursor, got %s", cursor)
	}

	// Test MarkItemRead & ToggleItemStarred
	itemID := items[0].ID
	if err := db.MarkItemRead(itemID, 1); err != nil {
		t.Fatalf("Failed to mark read: %v", err)
	}
	if err := db.ToggleItemStarred(itemID, 1); err != nil {
		t.Fatalf("Failed to star item: %v", err)
	}

	items, _, _ = db.GetScrapedItems(ItemsFilter{Starred: intPtr(1)})
	if len(items) != 1 {
		t.Errorf("Expected 1 starred item, got %d", len(items))
	}

	// Test Fetch Logs
	log := FetchLog{
		SourceID:   "test-source",
		StartedAt:  time.Now().Add(-10 * time.Minute),
		FinishedAt: timePtr(time.Now()),
		Status:     "success",
		ItemsFound: 5,
		ItemsAdded: 1,
	}
	logID, err := db.InsertFetchLog(log)
	if err != nil {
		t.Fatalf("Failed to insert fetch log: %v", err)
	}
	if logID <= 0 {
		t.Errorf("Expected positive logID, got %d", logID)
	}

	logs, err := db.GetFetchLogs("test-source", 10)
	if err != nil {
		t.Fatalf("Failed to get fetch logs: %v", err)
	}
	if len(logs) != 1 || logs[0].ItemsAdded != 1 {
		t.Errorf("Unexpected logs: %+v", logs)
	}

	// Test DeleteSource
	if err := db.DeleteSource("test-source"); err != nil {
		t.Fatalf("Failed to delete source: %v", err)
	}
	src, _ = db.GetSource("test-source")
	if src != nil {
		t.Errorf("Source should have been deleted")
	}
}

func intPtr(i int) *int {
	return &i
}

func timePtr(t time.Time) *time.Time {
	return &t
}

func TestFetchLogMigrationFromVersion7(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v7.db")
	legacy, err := NewDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.InsertSource(Source{ID: "legacy-log", Name: "Legacy", URL: "https://example.com", Type: "rss", Schedule: "@hourly"}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"DROP TABLE fetch_log_items",
		"ALTER TABLE fetch_logs DROP COLUMN trigger_type",
		"ALTER TABLE fetch_logs DROP COLUMN summary",
		"ALTER TABLE fetch_logs DROP COLUMN items_updated",
		"ALTER TABLE fetch_logs DROP COLUMN items_skipped",
		"ALTER TABLE fetch_logs DROP COLUMN items_failed",
		"INSERT INTO fetch_logs (id, source_id, status, items_added) VALUES (99, 'legacy-log', 'success', 2)",
		"PRAGMA user_version = 7",
	} {
		if _, err := legacy.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := NewDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version < 8 {
		t.Fatalf("expected schema >= v8, got %d (%v)", version, err)
	}
	log, err := db.GetFetchLog(99)
	if err != nil || log == nil || log.Status != "success" || log.ItemsAdded != 2 || log.Trigger != "manual" {
		t.Fatalf("legacy log was not preserved: %+v (%v)", log, err)
	}
	if _, err := db.InsertFetchLogItem(FetchLogItem{LogID: 99, SourceID: "legacy-log", Status: "stored"}); err != nil {
		t.Fatal(err)
	}
	details, err := db.GetFetchLogItems(99)
	if err != nil || len(details) != 1 || details[0].Status != "stored" {
		t.Fatalf("new log details could not be read: %+v (%v)", details, err)
	}
}

func TestDatabaseReaderPoolAndPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pool.db")
	db, err := NewDatabase(path)
	if err != nil {
		t.Fatalf("NewDatabase: %v", err)
	}
	defer db.Close()

	if db.rdb == db.db {
		t.Fatal("file database should use a separate reader pool")
	}
	var mode string
	if err := db.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("writer journal_mode = %q, err=%v; want wal", mode, err)
	}
	var syncMode int
	if err := db.db.QueryRow("PRAGMA synchronous").Scan(&syncMode); err != nil || syncMode != 1 {
		t.Fatalf("writer synchronous = %d, err=%v; want 1 (NORMAL)", syncMode, err)
	}
	var cache int
	if err := db.rdb.QueryRow("PRAGMA cache_size").Scan(&cache); err != nil || cache != -8000 {
		t.Fatalf("reader cache_size = %d, err=%v; want -8000", cache, err)
	}

	// A committed write on the writer is immediately visible to the reader.
	if err := db.InsertSource(Source{ID: "pool-src", Name: "Pool", Type: "rss", URL: "https://example.com/feed", Schedule: "@hourly", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatalf("InsertSource: %v", err)
	}
	if src, err := db.GetSource("pool-src"); err != nil || src == nil {
		t.Fatalf("reader did not see committed write: src=%v err=%v", src, err)
	}

	// While the writer holds an open write transaction, reader queries must
	// still complete instead of waiting for the single writer connection.
	tx, err := db.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO sources(id,name,type,url,schedule,enabled,default_category,config) VALUES('tx-src','Tx','rss','https://example.com/tx','@hourly',1,'','{}')"); err != nil {
		t.Fatalf("tx insert: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := db.GetSources()
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("reader query failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reader query blocked behind the writer transaction")
	}
}

func TestNewDatabaseRelativePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	db, err := NewDatabase("grabby.db")
	if err != nil {
		t.Fatalf("NewDatabase with relative path: %v", err)
	}
	defer db.Close()
	if _, err := db.GetSources(); err != nil {
		t.Fatalf("reader query on relative path database: %v", err)
	}
}
