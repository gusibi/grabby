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

func TestClusterResourceIdentity(t *testing.T) {
	a := normalizeURLForCluster("https://youtube.com/watch?v=a")
	if a == normalizeURLForCluster("https://youtube.com/watch?v=b") || a != normalizeURLForCluster("https://youtube.com/watch?utm_medium=feed&v=a") {
		t.Fatal("resource identity lost")
	}
}

func TestBilingualRelease(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		title string
		n     int
	}{{"OpenAI 正式发布 GPT-5.2", 1}, {"GPT-5.2 价格实测", 2}, {"发布 GPT-5.3", 2}, {"即将发布 GPT-5.2", 2}, {"发布 GPT-5.2 mini", 2}} {
		got := ClusterItems([]item.ScrapedItemWithAI{{ScrapedItem: item.ScrapedItem{Title: "OpenAI launches GPT-5.2", FetchedAt: now}}, {ScrapedItem: item.ScrapedItem{Title: tc.title, FetchedAt: now}}})
		if len(got) != tc.n {
			t.Errorf("%s: got %d", tc.title, len(got))
		}
	}
}

func TestSemanticEventKeyClustering(t *testing.T) {
	now := time.Now()
	items := []item.ScrapedItemWithAI{
		{ScrapedItem: item.ScrapedItem{ID: 1, Title: "OpenAI launches new coding agent", FetchedAt: now}, EventKey: "openai-codex:release"},
		{ScrapedItem: item.ScrapedItem{ID: 2, Title: "实测这个新工具，程序员又要失眠了", FetchedAt: now}, EventKey: "openai-codex:release"},
		{ScrapedItem: item.ScrapedItem{ID: 3, Title: "OpenAI Codex pricing breakdown", FetchedAt: now}, EventKey: "openai-codex:pricing"},
	}
	got := ClusterItems(items)
	if len(got) != 2 {
		t.Fatalf("expected 2 clusters (same event merged, pricing separate), got %d", len(got))
	}
	if len(got[0].Related) != 1 || got[0].Related[0].ID != 2 {
		t.Fatalf("expected bilingual items to merge under shared event key, got %+v", got[0])
	}
}

// The AI emits misc:<id> for broad/opinion items. Those sentinels are not
// real event keys: two items must still fall back to title/release matching
// instead of being treated as two conflicting events.
func TestMiscEventKeysDoNotBlockFallback(t *testing.T) {
	now := time.Now()
	items := []item.ScrapedItemWithAI{
		{ScrapedItem: item.ScrapedItem{ID: 1, Title: "DeepSeek 发布 V4.1-Flash-1214", FetchedAt: now}, EventKey: "misc:1"},
		{ScrapedItem: item.ScrapedItem{ID: 2, Title: "DeepSeek-V4.1-Flash-1214", FetchedAt: now}, EventKey: "misc:2"},
		{ScrapedItem: item.ScrapedItem{ID: 3, Title: "OpenAI launches GPT-6.3", FetchedAt: now}, EventKey: "misc:3"},
		{ScrapedItem: item.ScrapedItem{ID: 4, Title: "GPT-6.3 pricing breakdown", FetchedAt: now}, EventKey: "openai:gpt-6.3:pricing"},
	}
	got := ClusterItems(items)
	if len(got) != 3 {
		t.Fatalf("expected 3 clusters (two DeepSeek misc items merge, unrelated items stay apart), got %d: %+v", len(got), got)
	}
}

// A long announcement tweet, a short RSS headline, a Chinese release headline
// with the verb between product and version, and a review of the same model
// should all become one topic.
func TestVersionedReleaseClustersAcrossLengthsAndLanguages(t *testing.T) {
	now := time.Now()
	titles := []string{
		"DeepSeek (@deepseek_ai)：🚀 DeepSeek-V4.1-Flash-1214 is here! More autonomy. Less effort. Now live...",
		"DeepSeek 发布 V4.1-Flash-1214",
		"DeepSeek-v4.1-Flash-1214",
		"DeepSeek V4.1 Flash 上线 OpenRouter",
		"DeepSeek 公布 V4.1-Flash-1214 自训练能力评测",
	}
	var items []item.ScrapedItemWithAI
	for i, title := range titles {
		items = append(items, item.ScrapedItemWithAI{ScrapedItem: item.ScrapedItem{
			ID: int64(i + 1), Title: title, URL: "https://example.com/" + string(rune('a'+i)),
			PublishedAt: &now, FetchedAt: now,
		}})
	}
	got := ClusterItems(items)
	if len(got) != 1 || len(got[0].Related) != len(titles)-1 {
		t.Fatalf("expected one topic with %d related items, got %+v", len(titles)-1, got)
	}
}

func TestDifferentVersionsStaySeparate(t *testing.T) {
	now := time.Now()
	items := []item.ScrapedItemWithAI{
		{ScrapedItem: item.ScrapedItem{ID: 1, Title: "DeepSeek 发布 V4.1-Flash-1214", FetchedAt: now}},
		{ScrapedItem: item.ScrapedItem{ID: 2, Title: "DeepSeek 发布 V4.2", FetchedAt: now}},
	}
	if got := ClusterItems(items); len(got) != 2 {
		t.Fatalf("different versions merged: %+v", got)
	}
}

func TestManualTopicOverridesSplitAndMerge(t *testing.T) {
	now := time.Now()
	old := now.Add(-100 * time.Hour)
	base := func(id int64, key string, at time.Time) item.ScrapedItemWithAI {
		return item.ScrapedItemWithAI{
			ScrapedItem: item.ScrapedItem{ID: id, Title: "AI Claude Agent SDK launch notes", URL: "https://example.com/" + string(rune('a'+id)), PublishedAt: &at, FetchedAt: at},
			EventKey:    key,
		}
	}
	// Manual merge overrides the automatic time window.
	merged := ClusterItems([]item.ScrapedItemWithAI{base(1, "manual:merge:1", old), base(2, "manual:merge:1", now)})
	if len(merged) != 1 || len(merged[0].Related) != 1 {
		t.Fatalf("manual merge should group regardless of age, got %+v", merged)
	}
	// A manually split item stays alone even when the title still matches its old siblings.
	split := ClusterItems([]item.ScrapedItemWithAI{base(1, "manual:split:1", now), base(2, "", now)})
	if len(split) != 2 {
		t.Fatalf("manual split should keep matching titles apart, got %+v", split)
	}
}

func TestConservativeTitleMatchStricter(t *testing.T) {
	same := "OpenAI launches GPT-5.2 with better coding"
	broken := []string{
		"OpenAI GPT-5.2 is coming next month",
		"OpenAI GPT-5.2 pricing changes for enterprise",
		"OpenAI GPT-5.2 review from developers",
	}
	for _, title := range broken {
		if ConservativeTitleMatch(same, title) {
			t.Errorf("unrelated story merged by ConservativeTitleMatch: %q", title)
		}
	}
	if !ConservativeTitleMatch(same, "OpenAI launches GPT-5.2 with better coding benchmarks") {
		t.Errorf("expected near-identical headlines to match")
	}
}
