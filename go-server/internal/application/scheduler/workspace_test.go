package scheduler

import (
	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
	"go.uber.org/zap"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceSchedule(t *testing.T) {
	db, err := sqlite.NewDatabase(filepath.Join(t.TempDir(), "desk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w, err := db.SaveWorkspace(curation.Workspace{Name: "cron", DailyAt: "08:30"})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.InsertSource(sqlite.Source{ID: "demo", Name: "demo", Type: "rss", URL: "https://example.org/feed", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	itemID, err := db.InsertScrapedItem(sqlite.ScrapedItem{Title: "sample", SourceID: "demo", URL: "https://x.com/demo", FetchedAt: time.Now(), Metadata: `{"tweet_id":"123","view_count":800}`})
	if err != nil {
		t.Fatal(err)
	}
	s := NewScheduler(db, nil, nil, zap.NewNop())
	at := time.Date(2026, 12, 13, 8, 30, 0, 0, time.Local)
	check := func(want int) {
		t.Helper()
		runs, err := db.WorkspaceRuns(w.ID, "")
		if err != nil || len(runs) != want {
			t.Fatalf("runs=%d want %d: %v", len(runs), want, err)
		}
		if want > 0 && (len(runs[0].Groups) != 1 || len(runs[0].Groups[0].IDs) != 1 || runs[0].Groups[0].IDs[0] != itemID) {
			t.Fatal("snapshot missing ranked item")
		}
		if want > 0 && runs[0].Trigger != "scheduled" {
			t.Fatal("wrong trigger")
		}
	}
	s.runWorkspaces(at.Add(-time.Minute))
	check(0)
	s.runWorkspaces(at.Add(3 * time.Hour))
	s.runWorkspaces(at.Add(4 * time.Hour))
	check(1)
	for i := 1; i <= 32; i++ {
		s.runWorkspaces(at.AddDate(0, 0, i))
	}
	check(30)
	w.Archived = true
	if _, err = db.SaveWorkspace(w); err != nil {
		t.Fatal(err)
	}
	s.runWorkspaces(at.AddDate(0, 0, 33))
	runs, err := db.WorkspaceRuns(w.ID, "")
	if err != nil || !runs[0].At.Equal(at.AddDate(0, 0, 32)) {
		t.Fatal("archived job executed")
	}
}
