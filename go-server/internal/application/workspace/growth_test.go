package workspace

import (
	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
	"testing"
	"time"
)

func TestRates(t *testing.T) {
	now := time.Now()
	sample := func(h, v int) curation.Observation {
		return curation.Observation{At: now.Add(-time.Duration(h) * time.Hour), Metrics: curation.Metrics{Views: v}}
	}
	observations := []curation.Observation{sample(0, 500), sample(1, 400), sample(6, 200), sample(24, 100)}
	got := Rates(1, "X", observations, now)
	if len(got) != 3 || got[0].Delta != 300 || got[1].Delta != 100 || got[2].Delta != 400 {
		t.Fatal(got)
	}
	if len(Rates(1, "X", observations, now.Add(2*time.Hour))) != 0 || len(Rates(1, "X", []curation.Observation{sample(0, 5), sample(6, 12)}, now)) != 0 {
		t.Fatal("stale or reset")
	}
	var items []sqlite.ScrapedItemWithAI
	var groups []curation.TopicSample
	h := map[int64][]curation.Observation{}
	for i := int64(1); i <= 6; i++ {
		url := "https://x.com/demo"
		if i == 6 {
			url = "https://youtube.com/demo"
		}
		items = append(items, sqlite.ScrapedItemWithAI{ScrapedItem: sqlite.ScrapedItem{ID: i, URL: url}})
		groups = append(groups, curation.TopicSample{IDs: []int64{i}})
		h[i] = []curation.Observation{sample(0, int(100+i)), sample(6, 100)}
	}
	applyGrowth(groups, items, h, now)
	if groups[0].IDs[0] != 5 || groups[0].Momentum != 40 || groups[5].Momentum != 0 {
		t.Fatal(groups)
	}
}
