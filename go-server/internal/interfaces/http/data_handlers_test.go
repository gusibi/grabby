package httpiface

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-server/internal/infrastructure/sqlite"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
)

func unzipEntries(t *testing.T, body []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		out[f.Name] = data
	}
	return out
}

func TestDataExportProducesRedactedArchive(t *testing.T) {
	db := newConfigTestDB(t)
	if err := db.InsertSource(sqlite.Source{
		ID: "feed", Name: "Feed", Type: "rss", URL: "https://example.com/feed.xml",
		Schedule: "0 * * * *", Enabled: 1, DefaultCategory: "auto", Config: "{}", Category: "Tech",
	}); err != nil {
		t.Fatalf("InsertSource: %v", err)
	}
	if _, err := db.InsertScrapedItem(sqlite.ScrapedItem{
		SourceID: "feed", Title: "导出测试", URL: "https://example.com/item",
		FetchedAt: time.Now(),
	}); err != nil {
		t.Fatalf("InsertScrapedItem: %v", err)
	}
	if err := db.SaveSetting("ai_api_key", "sk-export-secret"); err != nil {
		t.Fatalf("SaveSetting: %v", err)
	}
	if err := db.SaveSetting("asr_api_key", "sk-asr-secret"); err != nil {
		t.Fatalf("SaveSetting: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/data/export", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	if err := handleDataExport(Dependencies{DB: db, Logger: zap.NewNop()})(c); err != nil {
		t.Fatalf("handleDataExport: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if disposition := rec.Header().Get(echo.HeaderContentDisposition); !strings.Contains(disposition, "grabby-export-") {
		t.Fatalf("missing attachment filename: %q", disposition)
	}

	entries := unzipEntries(t, rec.Body.Bytes())
	for _, name := range []string{"grabby.db", "config.json", "README.txt"} {
		if _, ok := entries[name]; !ok {
			t.Fatalf("archive is missing %s (has %v)", name, entryNames(entries))
		}
	}
	if bytes.Contains(entries["config.json"], []byte("sk-export-secret")) {
		t.Fatal("config.json still contains the API key")
	}

	dbPath := filepath.Join(t.TempDir(), "export.db")
	if err := os.WriteFile(dbPath, entries["grabby.db"], 0o600); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer conn.Close()

	var items int
	if err := conn.QueryRow("SELECT COUNT(*) FROM scraped_items").Scan(&items); err != nil {
		t.Fatalf("count items: %v", err)
	}
	if items != 1 {
		t.Fatalf("snapshot has %d items, want 1", items)
	}
	for _, key := range []string{"ai_api_key", "asr_api_key"} {
		var value string
		if err := conn.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value); err != nil {
			t.Fatalf("read %s: %v", key, err)
		}
		if value != "" {
			t.Fatalf("%s was exported in clear text", key)
		}
	}
}

func TestDataWipeClearsContentAndKeepsSources(t *testing.T) {
	db := newConfigTestDB(t)
	if err := db.InsertSource(sqlite.Source{
		ID: "feed", Name: "Feed", Type: "rss", URL: "https://example.com/feed.xml",
		Schedule: "0 * * * *", Enabled: 1, DefaultCategory: "auto", Config: "{}",
	}); err != nil {
		t.Fatalf("InsertSource: %v", err)
	}
	if _, err := db.InsertScrapedItem(sqlite.ScrapedItem{
		SourceID: "feed", Title: "待清除", URL: "https://example.com/item", FetchedAt: time.Now(),
	}); err != nil {
		t.Fatalf("InsertScrapedItem: %v", err)
	}
	if err := db.SaveSetting("ai_api_key", "sk-keep"); err != nil {
		t.Fatalf("SaveSetting: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/data/wipe", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	if err := handleDataWipe(Dependencies{DB: db, Logger: zap.NewNop()})(c); err != nil {
		t.Fatalf("handleDataWipe: %v", err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if n, err := db.CountItems(); err != nil || n != 0 {
		t.Fatalf("items after wipe = %d, err = %v; want 0", n, err)
	}
	sources, err := db.GetSources()
	if err != nil {
		t.Fatalf("GetSources: %v", err)
	}
	kept := false
	for _, src := range sources {
		if src.ID == "feed" {
			kept = true
		}
	}
	if !kept {
		t.Fatal("wipe removed the source definition, want it kept")
	}
	if key, err := db.GetSetting("ai_api_key", ""); err != nil || key != "sk-keep" {
		t.Fatalf("AI key after wipe = %q, err = %v; want kept", key, err)
	}
}

func entryNames(entries map[string][]byte) []string {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	return names
}
