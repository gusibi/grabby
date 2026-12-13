package scheduler

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/source"
	"go-server/internal/infrastructure/sqlite"
)

func TestCatchUpBeforeDailyBoardAndGuards(t *testing.T) {
	db, err := sqlite.NewDatabase(filepath.Join(t.TempDir(), "catchup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w, err := db.SaveWorkspace(curation.Workspace{Name: "daily", DailyAt: "08:30"})
	if err != nil {
		t.Fatal(err)
	}
	w.Brief.SourceIDs = []string{"rss-ok", "rss-fail", "monid-unauth", "rss-off"}
	if w, err = db.SaveWorkspace(w); err != nil {
		t.Fatal(err)
	}

	yesterday := time.Date(2026, 12, 12, 8, 5, 0, 0, time.Local)
	okStatus := "success"
	// 1. Free RSS source due at 08:00 every day (last fetched yesterday 08:05)
	if err = db.InsertSource(sqlite.Source{
		ID: "rss-ok", Name: "RSS OK", Type: "rss", URL: "https://example.org/ok.xml",
		Schedule: "0 8 * * *", Enabled: 1, Config: "{}",
		LastFetchAt: &yesterday, LastFetchStatus: &okStatus,
	}); err != nil {
		t.Fatal(err)
	}
	// 2. Failing source due at 08:00
	if err = db.InsertSource(sqlite.Source{
		ID: "rss-fail", Name: "RSS Fail", Type: "rss", URL: "https://example.org/fail.xml",
		Schedule: "0 8 * * *", Enabled: 1, Config: "{}",
		LastFetchAt: &yesterday, LastFetchStatus: &okStatus,
	}); err != nil {
		t.Fatal(err)
	}
	// 3. Unauthorized paid Monid source (no max_cost) -> must NOT auto-fetch
	if err = db.InsertSource(sqlite.Source{
		ID: "monid-unauth", Name: "Monid Unauth", Type: "monid", URL: "",
		Schedule: "0 8 * * *", Enabled: 1, Config: `{"mode":"x","query":"ai"}`,
	}); err != nil {
		t.Fatal(err)
	}
	// 4. Disabled source -> must NOT fetch
	if err = db.InsertSource(sqlite.Source{
		ID: "rss-off", Name: "RSS Off", Type: "rss", URL: "https://example.org/off.xml",
		Schedule: "0 8 * * *", Enabled: 0, Config: "{}",
	}); err != nil {
		t.Fatal(err)
	}

	s := NewScheduler(db, nil, nil, zap.NewNop())
	var okRuns, failRuns, paidRuns atomic.Int32
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.Local)

	s.SetRunSourceFunc(func(ctx context.Context, src source.Source, trigger string) (int, error) {
		switch src.ID {
		case "rss-ok":
			okRuns.Add(1)
			pub := now.Add(-30 * time.Minute)
			_, _ = db.InsertScrapedItem(sqlite.ScrapedItem{
				SourceID: src.ID, OriginSource: src.Name, Title: "Fresh Morning Launch Story",
				URL: "https://example.org/fresh-story", PublishedAt: &pub, FetchedAt: now,
				Metadata: `{"view_count":500}`,
			})
			_ = db.UpdateSourceFetchStatus(src.ID, "success", nil, nil)
			return 1, nil
		case "rss-fail":
			failRuns.Add(1)
			_ = db.UpdateSourceFetchStatus(src.ID, "error", nil, nil)
			return 0, fmt.Errorf("network timeout")
		case "monid-unauth":
			paidRuns.Add(1)
			return 0, nil
		default:
			t.Errorf("unexpected source fetched: %s", src.ID)
			return 0, nil
		}
	})

	// App wakes up at 09:00 (after 08:00 fetch & 08:30 daily board).
	s.runWorkspaces(now)

	if okRuns.Load() != 1 {
		t.Fatalf("rss-ok runs=%d want 1", okRuns.Load())
	}
	if failRuns.Load() != 1 {
		t.Fatalf("rss-fail runs=%d want 1", failRuns.Load())
	}
	if paidRuns.Load() != 0 {
		t.Fatalf("unauthorized paid source must never run, got %d", paidRuns.Load())
	}

	// Verify today's frozen daily board includes the freshly caught-up item AND marks partial failure.
	boards, err := db.DailyBoards(w.ID)
	if err != nil || len(boards) != 1 {
		t.Fatalf("daily boards=%d err=%v want 1", len(boards), err)
	}
	b := boards[0]
	if b.Day != "2026-12-13" || b.Completeness != "partial" {
		t.Fatalf("board day=%s completeness=%s want 2026-12-13 partial", b.Day, b.Completeness)
	}
	if len(b.Picks) != 1 || b.Picks[0].Title != "Fresh Morning Launch Story" {
		t.Fatalf("picks=%+v want Fresh Morning Launch Story", b.Picks)
	}

	// Calling CatchUpWorkspace immediately again must NOT re-fetch rss-ok (already caught up)
	// or rss-fail (within backoff window).
	sum2 := s.CatchUpWorkspace(context.Background(), w.ID, now.Add(2*time.Minute))
	if sum2.Fetched != 0 || sum2.SkippedPaid != 1 {
		t.Fatalf("second catchup=%+v want Fetched=0 SkippedPaid=1", sum2)
	}
}
