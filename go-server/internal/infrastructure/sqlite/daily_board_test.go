package sqlite

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPatchItemCountersAppendsObservation(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "counters.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err = db.InsertSource(Source{ID: "x-1", Name: "X", Type: "twitter", URL: "https://x.com/home", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}
	id, err := db.InsertScrapedItem(ScrapedItem{
		SourceID: "x-1", OriginSource: "X · @alice", Title: "AI Agent Release",
		URL: "https://x.com/alice/status/1001", Content: "body",
		Metadata: `{"view_count":100,"favorite_count":10}`,
	})
	if err != nil || id <= 0 {
		t.Fatalf("insert failed: id=%d err=%v", id, err)
	}

	// Shift first observation back by 2 hours so the second observation has a distinct timestamp.
	if _, err = db.db.Exec("UPDATE item_observations SET stamp = stamp - 7200 WHERE item_id = ?", id); err != nil {
		t.Fatal(err)
	}

	if err = db.PatchItemCounters(id, map[string]any{"view_count": 450, "favorite_count": 42, "reply_count": 7, "retweet_count": 6, "quote_count": 3, "bookmark_count": 2}); err != nil {
		t.Fatalf("PatchItemCounters failed: %v", err)
	}

	obs, err := db.Observations([]int64{id}, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs[id]) != 2 {
		t.Fatalf("observations=%d want 2 (%+v)", len(obs[id]), obs[id])
	}
	if latest := obs[id][0].Metrics; latest.Likes != 42 || latest.Replies != 7 || latest.Shares != 6 || latest.Quotes != 3 || latest.Saves != 2 {
		t.Fatalf("missing counters: %+v", latest)
	}
	if obs[id][0].Metrics.Views != 450 || obs[id][1].Metrics.Views != 100 {
		t.Fatalf("unexpected views sequence: latest=%d prev=%d", obs[id][0].Metrics.Views, obs[id][1].Metrics.Views)
	}
}
