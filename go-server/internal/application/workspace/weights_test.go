package workspace

import (
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

func TestScoreWeightsShiftRanking(t *testing.T) {
	now := time.Now().UTC()
	pub := now.Add(-2 * time.Hour)
	quality := sqlite.ScrapedItemWithAI{
		QualityScore: 10,
		ScrapedItem: sqlite.ScrapedItem{
			ID: 1, URL: "https://example.com/deep-dive", Title: "Deep quality analysis",
			PublishedAt: &pub, FetchedAt: now,
		},
	}
	hot := sqlite.ScrapedItemWithAI{
		ScrapedItem: sqlite.ScrapedItem{
			ID: 2, URL: "https://x.com/demo/status/2", Title: "Viral post",
			PublishedAt: &pub, FetchedAt: now,
			Metadata: curation.PublicMetrics(`{"platform":"x","view_count":1000000,"like_count":50000}`),
		},
	}
	items := []sqlite.ScrapedItemWithAI{quality, hot}

	trendWeights := curation.TrendScoreWeights()
	trend := baseRank(items, now, curation.Brief{Weights: &trendWeights})
	if trend[0].Title != "Viral post" {
		t.Fatalf("trend weights should rank the hot item first: %+v", trend)
	}
	qualityWeights := curation.QualityScoreWeights()
	balanced := baseRank(items, now, curation.Brief{Weights: &qualityWeights})
	if balanced[0].Title != "Deep quality analysis" {
		t.Fatalf("quality weights should rank the quality item first: %+v", balanced)
	}
}

func TestDefaultScoreWeightsPreserveScores(t *testing.T) {
	now := time.Now().UTC()
	pub := now.Add(-2 * time.Hour)
	items := []sqlite.ScrapedItemWithAI{{
		QualityScore: 8,
		ScrapedItem: sqlite.ScrapedItem{
			ID: 1, SourceID: "src", URL: "https://example.com/a", Title: "Story",
			PublishedAt: &pub, FetchedAt: now,
			Metadata: curation.PublicMetrics(`{"platform":"x","view_count":5000,"like_count":200}`),
		},
	}}
	unset := baseRank(items, now, curation.Brief{})
	defaults := curation.DefaultScoreWeights()
	explicit := baseRank(items, now, curation.Brief{Weights: &defaults})
	if unset[0].Score != explicit[0].Score || unset[0].Score != explicit[0].SourceScore+explicit[0].Quality+explicit[0].Recency+explicit[0].Boost+explicit[0].Engagement+explicit[0].Velocity {
		t.Fatalf("default weights changed the score: unset=%d explicit=%+v", unset[0].Score, explicit[0])
	}
	zero := curation.ScoreWeights{}
	ignored := baseRank(items, now, curation.Brief{Weights: &zero})
	if ignored[0].Score != ignored[0].Boost {
		t.Fatalf("zero weights should leave only the scope boost: %+v", ignored[0])
	}
}

func TestScoreWeightScalingInGrowth(t *testing.T) {
	now := time.Now().UTC()
	pub := now.Add(-1 * time.Hour)
	item := sqlite.ScrapedItemWithAI{
		ScrapedItem: sqlite.ScrapedItem{
			ID: 1, URL: "https://x.com/demo/status/1", Title: "Story",
			PublishedAt: &pub, FetchedAt: now,
			Metadata: curation.PublicMetrics(`{"platform":"x","view_count":1000}`),
		},
	}
	obs := []curation.Observation{
		{At: now, Metrics: curation.Metrics{Views: 1000}},
		{At: now.Add(-1 * time.Hour), Metrics: curation.Metrics{Views: 500}},
	}
	weights := curation.ScoreWeights{Growth: 2, Sources: 0.5}
	groups := baseRank([]sqlite.ScrapedItemWithAI{item}, now, curation.Brief{Weights: &weights})
	base := groups[0].Score
	applyGrowthWeighted(groups, []sqlite.ScrapedItemWithAI{item}, map[int64][]curation.Observation{1: obs}, now, weights)
	want := base + scalePoints(groups[0].CrossScore, weights.Sources) + scalePoints(groups[0].Momentum, weights.Growth)
	if groups[0].Score != want {
		t.Fatalf("weighted growth score = %d, want %d", groups[0].Score, want)
	}
}
