package workspace

import (
	"fmt"
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

func TestMegathreadAndLowQualityDampening(t *testing.T) {
	now := time.Now().UTC()
	pub := now.Add(-6 * time.Hour)
	items := []sqlite.ScrapedItemWithAI{
		{
			QualityScore: 3,
			ScrapedItem: sqlite.ScrapedItem{
				ID: 1, SourceID: "reddit", URL: "https://www.reddit.com/r/ClaudeAI/comments/1",
				Title: "Show us what you've created with Claude!", PublishedAt: &pub, FetchedAt: now,
				Metadata: curation.PublicMetrics(`{"platform":"reddit","score":56,"comment_count":226}`),
			},
		},
		{
			QualityScore: 9,
			ScrapedItem: sqlite.ScrapedItem{
				ID: 2, SourceID: "rss", URL: "https://aihot.news/items/2",
				Title: "Google and ETH prove hash tables require randomness", PublishedAt: &pub, FetchedAt: now,
			},
		},
		{
			QualityScore: 2,
			ScrapedItem: sqlite.ScrapedItem{
				ID: 3, SourceID: "x", URL: "https://x.com/spam/status/3",
				Title: "Free promo hack get 5 accounts now", PublishedAt: &pub, FetchedAt: now,
				Metadata: curation.PublicMetrics(`{"platform":"x","view_count":250000,"favorite_count":100}`),
			},
		},
		{
			QualityScore: 8,
			ScrapedItem: sqlite.ScrapedItem{
				ID: 4, SourceID: "x", URL: "https://x.com/dev/status/4",
				Title: "Deep architecture guide to Pi agent design", PublishedAt: &pub, FetchedAt: now,
				Metadata: curation.PublicMetrics(`{"platform":"x","view_count":100000,"favorite_count":1200,"reply_count":80}`),
			},
		},
	}
	groups := baseRank(items, now, curation.Brief{})
	for _, g := range groups {
		if g.IDs[0] == 1 && !g.Noise {
			t.Fatalf("expected megathread to be marked Noise: %+v", g)
		}
	}
	if groups[0].IDs[0] != 4 && groups[0].IDs[0] != 2 {
		t.Fatalf("expected high-quality X or Web item first, got id=%d (%s) score=%d", groups[0].IDs[0], groups[0].Title, groups[0].Score)
	}
	if groups[len(groups)-1].IDs[0] != 1 {
		t.Fatalf("expected megathread ranked last, got %+v", groups)
	}
}

func TestRedditRatioCappedInVelocity(t *testing.T) {
	mega := curation.Metrics{Platform: "Reddit", Score: 50, Replies: 400}
	solid := curation.Metrics{Platform: "Reddit", Score: 300, Replies: 80}
	if velocityCounter(mega, "Reddit") >= velocityCounter(solid, "Reddit") {
		t.Fatalf("ratio'd post (%d) should not beat solid post (%d)", velocityCounter(mega, "Reddit"), velocityCounter(solid, "Reddit"))
	}
}

func TestSelectDailyPicksDiversityAndQualityFloor(t *testing.T) {
	mk := func(id int64, plat string, score, q int, noise bool) curation.PickInput {
		return curation.PickInput{
			Sample: curation.TopicSample{IDs: []int64{id}, Score: score, PrimaryPlatform: plat, RawQuality: q, Noise: noise},
			ItemURLs: map[int64]string{
				id: fmt.Sprintf("https://example.com/%s/%d", plat, id),
			},
			Titles:     map[int64]string{id: fmt.Sprintf("%s-%d", plat, id)},
			Platform:   plat,
			RawQuality: q,
			Noise:      noise,
		}
	}
	inputs := []curation.PickInput{
		mk(1, "Reddit", 95, 3, true),  // megathread, must be excluded
		mk(2, "Reddit", 85, 8, false), // top reddit
		mk(3, "Reddit", 82, 7, false), // 2nd reddit
		mk(4, "Reddit", 80, 7, false), // 3rd reddit (capped out)
		mk(5, "Reddit", 78, 7, false), // 4th reddit (capped out)
		mk(6, "X", 65, 8, false),      // top X
		mk(7, "Web", 60, 9, false),    // top Web
		mk(8, "小红书", 55, 7, false),    // top XHS
		mk(9, "X", 50, 2, false),      // low quality X, must be excluded
	}
	picked := curation.SelectDailyPicks(inputs, nil, 5)
	if len(picked) != 5 {
		t.Fatalf("expected 5 picks, got %d: %v", len(picked), picked)
	}
	counts := map[string]int{}
	for _, idx := range picked {
		in := inputs[idx]
		if in.Noise || in.RawQuality <= 4 {
			t.Fatalf("picked noise/low-quality item: %+v", in)
		}
		counts[in.Platform]++
	}
	if counts["Reddit"] > 2 {
		t.Fatalf("Reddit exceeded cap of 2: %v", counts)
	}
	if counts["X"] < 1 || counts["Web"] < 1 || counts["小红书"] < 1 {
		t.Fatalf("expected X, Web, and 小红书 to be represented: %v", counts)
	}
}
