package workspace

import (
	"fmt"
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

func TestVelocityRewardsFastFreshCounters(t *testing.T) {
	now := time.Now().UTC()
	mk := func(id int64, hours int, views int) sqlite.ScrapedItemWithAI {
		at := now.Add(-time.Duration(hours) * time.Hour)
		return sqlite.ScrapedItemWithAI{ScrapedItem: sqlite.ScrapedItem{
			ID: id, URL: "https://x.com/u/status/" + string(rune('a'+id)),
			PublishedAt: &at, FetchedAt: now,
			Metadata: curation.PublicMetrics(fmt.Sprintf(`{"view_count":%d}`, views)),
		}}
	}
	items := []sqlite.ScrapedItemWithAI{
		mk(1, 1, 100000),  // 100k/hour
		mk(2, 1, 1000),    // 1k/hour
		mk(3, 12, 100000), // 8.3k/hour
	}
	scores := velocityScores(items, now)
	if scores[1] <= scores[2] {
		t.Fatalf("fast fresh item should beat slow fresh item: %v", scores)
	}
	if scores[1] <= scores[3] {
		t.Fatalf("fresh 100k/hour should beat 12h-old 100k total: %v", scores)
	}
}

func TestVelocityRequiresPublishTime(t *testing.T) {
	now := time.Now().UTC()
	item := sqlite.ScrapedItemWithAI{ScrapedItem: sqlite.ScrapedItem{
		ID: 1, URL: "https://www.reddit.com/r/demo/comments/1",
		FetchedAt: now,
		Metadata:  curation.PublicMetrics(`{"platform":"reddit","score":500,"comment_count":50}`),
	}}
	if got := velocityScores([]sqlite.ScrapedItemWithAI{item}, now); len(got) != 0 {
		t.Fatalf("missing publish time must not produce velocity: %v", got)
	}
}

func TestRedditActivityRewardsComments(t *testing.T) {
	mk := func(id int64, comments int) sqlite.ScrapedItemWithAI {
		return sqlite.ScrapedItemWithAI{ScrapedItem: sqlite.ScrapedItem{
			ID: id, URL: "https://www.reddit.com/r/demo/comments/" + string(rune('a'+id)),
			Metadata: curation.PublicMetrics(fmt.Sprintf(`{"platform":"reddit","score":100,"comment_count":%d}`, comments)),
		}}
	}
	scores := activity([]sqlite.ScrapedItemWithAI{mk(1, 2), mk(2, 80)})
	if scores[2] <= scores[1] {
		t.Fatalf("comment-heavy post should outrank upvote-only post: %v", scores)
	}
}
