package workspace

import (
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

func TestRecommendationEvidence(t *testing.T) {
	now := time.Now().UTC()
	makeItem := func(id int64, link, title, author, key string, hours int) sqlite.ScrapedItemWithAI {
		at := now.Add(-time.Duration(hours) * time.Hour)
		return sqlite.ScrapedItemWithAI{EventKey: key, ScrapedItem: sqlite.ScrapedItem{ID: id, SourceID: link, URL: link, Title: title, PublishedAt: &at, FetchedAt: now, Metadata: `{"Author":"` + author + `"}`}}
	}
	items := []sqlite.ScrapedItemWithAI{
		makeItem(1, "https://x.com/a/status/1", "New workflow", "a", "new", 7),
		makeItem(2, "https://youtube.com/watch?v=2", "Hands on", "b", "new", 6),
		makeItem(3, "https://reddit.com/c", "Hands on!", "c", "new", 6),
		makeItem(4, "https://tiktok.com/d", "A repost", "@a", "new", 6),
		makeItem(5, "https://x.com/e/status/5", "Old hit", "e", "old", 50),
		makeItem(6, "https://reddit.com/f", "Latest repost", "f", "old", 1),
	}
	obs := func(last, one, six int) []curation.Observation {
		return []curation.Observation{{At: now, Metrics: curation.Metrics{Views: last}}, {At: now.Add(-time.Hour), Metrics: curation.Metrics{Views: one}}, {At: now.Add(-6 * time.Hour), Metrics: curation.Metrics{Views: six}}}
	}
	hist := map[int64][]curation.Observation{1: obs(600, 200, 150), 2: obs(400, 100, 50), 5: obs(900000, 900000, 100000)}
	groups := baseRank(items, now, curation.Brief{})
	applyGrowth(groups, items, hist, now)
	if len(groups) != 2 || !groups[0].Accelerating || len(groups[0].RisingPlatforms) != 2 || len(groups[0].Platforms) != 2 || groups[0].CrossScore != 14 || groups[0].SourceScore != 13 {
		t.Fatalf("unexpected evidence %+v", groups)
	}
	if groups[1].Momentum != 0 || groups[1].Recency > 3 || groups[1].Accelerating {
		t.Fatal("stalled old story boosted", groups[1])
	}
	groups = Rank(items, now)
	if groups[0].CrossScore != 6 || len(groups[0].RisingPlatforms) > 0 {
		t.Fatal("mentions treated as growth", groups)
	}
	items[0].PublishedAt = nil
	one := baseRank(items[:1], now, curation.Brief{})
	applyGrowth(one, items[:1], map[int64][]curation.Observation{1: hist[1][:1]}, now)
	if !one[0].Estimated || one[0].Recency > 12 || one[0].Momentum != 0 || !one[0].AwaitingSample {
		t.Fatal(one)
	}
}
