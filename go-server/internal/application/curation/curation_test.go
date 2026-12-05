package curation

import (
	"testing"
	"time"

	domaincur "go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

func TestEvaluateRules(t *testing.T) {
	rules := []domaincur.CurationRule{
		{ID: 1, Name: "VIP OpenAI", Enabled: true, MatchType: "source_id", MatchValue: "openai-blog", Action: "vip"},
		{ID: 2, Name: "Tag Agent", Enabled: true, MatchType: "keyword", MatchValue: "agent", Action: "tag", ActionValue: "AI-Agent"},
		{ID: 3, Name: "Mute Promo", Enabled: true, MatchType: "keyword", MatchValue: "promo code", Action: "mute"},
		{ID: 4, Name: "Disabled", Enabled: false, MatchType: "keyword", MatchValue: "release", Action: "mute"},
	}

	it1 := item.ScrapedItem{
		SourceID: "openai-blog",
		Title:    "New AI Agent Release",
		URL:      "https://openai.com/blog/agent",
	}
	ev1 := EvaluateRules(rules, it1)
	if !ev1.VIP || ev1.Muted {
		t.Fatalf("expected VIP=true, Muted=false, got %+v", ev1)
	}
	if len(ev1.AddedTags) != 1 || ev1.AddedTags[0] != "AI-Agent" {
		t.Fatalf("expected tag AI-Agent, got %+v", ev1.AddedTags)
	}

	it2 := item.ScrapedItem{
		SourceID: "random-rss",
		Title:    "Limited Promo Code 50% off",
		URL:      "https://spam.example.com/deal",
	}
	ev2 := EvaluateRules(rules, it2)
	if !ev2.Muted {
		t.Fatalf("expected muted=true, got %+v", ev2)
	}
}

func TestClusterItemsCrossSource(t *testing.T) {
	now := time.Now()
	items := []item.ScrapedItemWithAI{
		{
			ScrapedItem: item.ScrapedItem{
				ID:           1,
				OriginSource: "X · @alice",
				Title:        "Anthropic launches Claude 4.5 with major coding improvements",
				URL:          "https://x.com/alice/status/1",
				PublishedAt:  &now,
			},
			QualityScore: 7,
		},
		{
			ScrapedItem: item.ScrapedItem{
				ID:           2,
				OriginSource: "Anthropic Blog",
				Title:        "Anthropic launches Claude 4.5 with major coding improvements",
				URL:          "https://anthropic.com/news/claude-4-5",
				PublishedAt:  &now,
			},
			QualityScore: 9,
			RuleFlags:    "vip",
		},
		{
			ScrapedItem: item.ScrapedItem{
				ID:           3,
				OriginSource: "r/golang",
				Title:        "Go 1.27 garbage collector latency benchmark",
				URL:          "https://reddit.com/r/golang/comments/xyz",
				PublishedAt:  &now,
			},
			QualityScore: 8,
		},
	}

	clusters := ClusterItems(items)
	if len(clusters) != 2 {
		t.Fatalf("expected 2 clusters, got %d", len(clusters))
	}
	if clusters[0].Primary.ID != 2 || len(clusters[0].Related) != 1 || clusters[0].Related[0].ID != 1 {
		t.Fatalf("expected VIP blog post as primary and tweet as related, got %+v", clusters[0])
	}
}
