package httpiface

import (
	"testing"
	"time"

	"go-server/internal/infrastructure/sqlite"
)

func TestSanitizeCaptureTarget(t *testing.T) {
	got := sanitizeCaptureTarget("https://user:pass@example.com/a?token=secret&q=go#top")
	if got != "https://example.com/a?q=go&token=redacted#top" {
		t.Fatalf("sanitizeCaptureTarget = %q", got)
	}
	if got := sanitizeCaptureTarget("ai agents"); got != "ai agents" {
		t.Fatalf("query target should pass through, got %q", got)
	}
}

func TestCaptureLogsPersistAndReturnNewestFirst(t *testing.T) {
	db, err := sqlite.NewDatabase(t.TempDir() + "/capture.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	base := time.Now().UTC()
	if err := db.InsertCaptureLog(sqlite.CaptureLog{Action: "extract", Target: "https://example.com/a", Status: "success", Summary: "ok", Count: 120, CreatedAt: base}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertCaptureLog(sqlite.CaptureLog{Action: "twitter_search", Target: "golang", Status: "error", ErrorMessage: "no tweets captured", CreatedAt: base.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.GetCaptureLogs(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Action != "twitter_search" || rows[1].Action != "extract" {
		t.Fatalf("GetCaptureLogs = %+v", rows)
	}
	if rows[0].ErrorMessage != "no tweets captured" || rows[1].Count != 120 {
		t.Fatalf("capture log fields not preserved: %+v", rows)
	}
}
