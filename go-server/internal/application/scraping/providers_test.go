package scraping

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go-server/internal/application/reddit"
	"go-server/internal/application/xiaohongshu"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

type customMockProvider struct{}

func (m *customMockProvider) Descriptor() ingestion.ProviderDescriptor {
	return ingestion.ProviderDescriptor{
		Type:            "custom_mock",
		Name:            "Custom Mock",
		DefaultCategory: "news",
		URLRequired:     false,
		ConfigSchema: []ingestion.FieldSpec{
			{Key: "topic", Label: "Topic", Type: ingestion.FieldString},
		},
	}
}

func (m *customMockProvider) ValidateConfig(_ json.RawMessage) error { return nil }

func (m *customMockProvider) Fetch(_ context.Context, req ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	now := time.Now()
	return &ingestion.FetchResult{
		Items: []item.ScrapedItem{
			{
				SourceID:     req.Source.ID,
				OriginSource: "MockFeed",
				Title:        "Pluggable Provider Works",
				URL:          "https://mock.example.com/item-1",
				Summary:      "Summary from pluggable provider",
				Content:      "Full body from pluggable provider",
				Category:     "news",
				PublishedAt:  &now,
			},
		},
	}, nil
}

func TestScraperBuiltinProvidersAndCustomRegistration(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	descs := s.Providers()
	want := map[string]bool{
		"rss": false, "web_scrape": false, "api": false,
		"youtube": false, "podcast": false, "twitter": false,
		"reddit": false, "xiaohongshu": false,
	}
	for _, d := range descs {
		if _, ok := want[d.Type]; ok {
			want[d.Type] = true
		}
	}
	for typ, found := range want {
		if !found {
			t.Fatalf("expected built-in provider %q to be registered", typ)
		}
	}

	if err := s.RegisterProvider(&customMockProvider{}); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}

	src := source.Source{
		ID:       "src-custom-1",
		Name:     "My Custom Source",
		Type:     "custom_mock",
		Schedule: "0 * * * *",
		Enabled:  1,
		Config:   `{"topic":"ai"}`,
	}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil {
		t.Fatalf("RunSource custom_mock: %v", err)
	}
	if added != 1 {
		t.Fatalf("expected 1 added item, got %d", added)
	}

	stored, err := db.GetScrapedItemFullByURL("https://mock.example.com/item-1")
	if err != nil || stored == nil {
		t.Fatalf("expected stored item, got %v, err=%v", stored, err)
	}
	if stored.Title != "Pluggable Provider Works" {
		t.Fatalf("unexpected title: %q", stored.Title)
	}
}

func TestRedditProviderFetchAndFilter(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	rp := NewRedditProvider(s)
	rp.fetchFn = func(_ context.Context, _ source.Source, _ RedditConfig) ([]reddit.Post, error) {
		return []reddit.Post{
			{
				ID:          "p1",
				Title:       "Low score post",
				Subreddit:   "golang",
				URL:         "https://www.reddit.com/r/golang/comments/p1/low/",
				Body:        "ignored",
				Score:       3,
				NumComments: 1,
				CreatedUTC:  float64(time.Now().Unix()),
			},
			{
				ID:          "p2",
				Title:       "High score Go 1.27 discussion",
				Author:      "gopher",
				Subreddit:   "golang",
				URL:         "https://www.reddit.com/r/golang/comments/p2/high/",
				Body:        "Detailed writeup on Go improvements.",
				Score:       120,
				NumComments: 45,
				CreatedUTC:  float64(time.Now().Unix()),
			},
		}, nil
	}
	if err := s.RegisterProvider(rp); err != nil {
		t.Fatalf("register stubbed reddit provider: %v", err)
	}

	src := source.Source{
		ID:       "src-reddit-go",
		Name:     "r/golang",
		Type:     "reddit",
		URL:      "https://www.reddit.com/r/golang/",
		Config:   `{"mode":"subreddit","subreddit":"golang","min_score":20}`,
		Category: "编程",
		Enabled:  1,
	}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil {
		t.Fatalf("RunSource reddit: %v", err)
	}
	if added != 1 {
		t.Fatalf("expected 1 reddit item after min_score filter, got %d", added)
	}
	stored, err := db.GetScrapedItemFullByURL("https://www.reddit.com/r/golang/comments/p2/high/")
	if err != nil || stored == nil {
		t.Fatalf("expected reddit item to be stored: %v", err)
	}
	if stored.OriginSource != "r/golang" {
		t.Fatalf("unexpected origin_source: %q", stored.OriginSource)
	}
}

func TestXiaohongshuProviderFetchAndFilter(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	xp := NewXiaohongshuProvider(s)
	xp.fetchFn = func(_ context.Context, _ source.Source, _ XiaohongshuConfig) ([]xiaohongshu.Note, error) {
		return []xiaohongshu.Note{
			{
				ID:         "n1",
				Title:      "少量点赞笔记",
				Desc:       "内容",
				Author:     "作者A",
				LikedCount: "12",
				URL:        "https://www.xiaohongshu.com/explore/n1",
			},
			{
				ID:         "n2",
				Title:      "爆款 AI 工作流分享",
				Desc:       "这是一篇很详细的 AI 工作流教程。",
				Author:     "作者B",
				LikedCount: "1.2万",
				URL:        "https://www.xiaohongshu.com/explore/n2",
				Images:     []string{"https://img.example.com/1.jpg"},
			},
		}, nil
	}
	if err := s.RegisterProvider(xp); err != nil {
		t.Fatalf("register stubbed xhs provider: %v", err)
	}

	src := source.Source{
		ID:       "src-xhs-ai",
		Name:     "小红书 AI",
		Type:     "xiaohongshu",
		Config:   `{"mode":"search","query":"AI 工作流","min_likes":100}`,
		Category: "AI",
		Enabled:  1,
	}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil {
		t.Fatalf("RunSource xiaohongshu: %v", err)
	}
	if added != 1 {
		t.Fatalf("expected 1 xhs item after min_likes filter, got %d", added)
	}
	stored, err := db.GetScrapedItemFullByURL("https://www.xiaohongshu.com/explore/n2")
	if err != nil || stored == nil {
		t.Fatalf("expected xhs item to be stored: %v", err)
	}
	if stored.OriginSource != "小红书 · 作者B" {
		t.Fatalf("unexpected origin_source: %q", stored.OriginSource)
	}
}

func TestXiaohongshuProviderEnrichesFullContentAndDedupsTokenURL(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	xp := NewXiaohongshuProvider(s)
	xp.detailPause = 0
	token := "tok1"
	detailCalls := 0
	xp.fetchFn = func(_ context.Context, _ source.Source, _ XiaohongshuConfig) ([]xiaohongshu.Note, error) {
		return []xiaohongshu.Note{
			{
				ID:         "n3",
				Title:      "学习属性大爆发 | 附 Prompt",
				Desc:       "",
				Author:     "数字生命卡兹克",
				AuthorID:   "62c98736000000001501e075",
				LikedCount: "827",
				URL:        "https://www.xiaohongshu.com/explore/n3?xsec_token=" + token,
				Images:     []string{"https://img.example.com/cover.jpg"},
			},
		}, nil
	}
	xp.fetchNoteFn = func(_ context.Context, noteURL string, _ XiaohongshuConfig) (*xiaohongshu.Note, error) {
		detailCalls++
		if !strings.Contains(noteURL, "xsec_token="+token) {
			t.Fatalf("expected tokenized URL for detail fetch, got %q", noteURL)
		}
		return &xiaohongshu.Note{
			ID:             "n3",
			Title:          "学习属性大爆发 | 附 Prompt",
			Desc:           "这是完整的正文内容，包含具体 Prompt 与思考过程。",
			Author:         "数字生命卡兹克",
			AuthorID:       "62c98736000000001501e075",
			LikedCount:     "827",
			CollectedCount: "520",
			CommentCount:   []string{"35", "42"}[detailCalls-1],
			ViewCount:      "1200", ShareCount: "51",
			Images: []string{"https://img.example.com/1.jpg", "https://img.example.com/2.jpg"},
			Comments: []xiaohongshu.Comment{
				{
					Author:    "读者甲",
					LikeCount: "13",
					Content:   "这些 prompt 怎么管理？",
					SubComments: []xiaohongshu.Comment{
						{Author: "数字生命卡兹克", Content: "放剪贴板收藏或 md 文档里。"},
					},
				},
			},
		}, nil
	}
	if err := s.RegisterProvider(xp); err != nil {
		t.Fatalf("register stubbed xhs provider: %v", err)
	}

	src := source.Source{
		ID:       "src-xhs-user",
		Name:     "卡兹克小红书",
		Type:     "xiaohongshu",
		URL:      "https://www.xiaohongshu.com/user/profile/62c98736000000001501e075",
		Config:   `{"mode":"user_notes"}`,
		Category: "AI",
		Enabled:  1,
	}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil || added != 1 {
		t.Fatalf("first run failed: added=%d err=%v", added, err)
	}
	if detailCalls != 1 {
		t.Fatalf("expected 1 detail fetch, got %d", detailCalls)
	}
	stored, err := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/n3")
	if err != nil || stored == nil || !strings.Contains(stored.URL, "xsec_token=tok1") {
		t.Fatalf("expected tokenized URL item stored: stored=%+v err=%v", stored, err)
	}
	if !strings.Contains(stored.Content, "这是完整的正文内容") || !strings.Contains(stored.Content, "https://img.example.com/2.jpg") || !strings.Contains(stored.Content, "### 热门评论") {
		t.Fatalf("expected full body, images, and comments in stored content, got:\n%s", stored.Content)
	}
	if !strings.Contains(stored.Metadata, `"collected_count":"520"`) {
		t.Fatalf("expected enriched collected_count in metadata, got: %s", stored.Metadata)
	}

	token = "tok2"
	added2, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil || added2 != 0 {
		t.Fatalf("second run should dedup: added=%d err=%v", added2, err)
	}
	updated, err := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/n3")
	if err != nil || updated == nil || updated.ID != stored.ID || !strings.Contains(updated.URL, "xsec_token=tok2") || detailCalls != 2 || !strings.Contains(updated.Metadata, `"comment_count":"42"`) || !strings.Contains(updated.Metadata, `"view_count":"1200"`) || !strings.Contains(updated.Metadata, `"share_count":"51"`) {
		t.Fatalf("existing note not refreshed: calls=%d updated=%+v err=%v", detailCalls, updated, err)
	}
}

func TestXiaohongshuProviderStoresPublishTimeMetricsAndSkipsOldNotes(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)
	xp := NewXiaohongshuProvider(s)
	xp.detailPause = 0
	recent := time.Now().Add(-2 * time.Hour).UnixMilli()
	old := time.Now().AddDate(0, 0, -30).UnixMilli()

	xp.fetchFn = func(_ context.Context, _ source.Source, _ XiaohongshuConfig) ([]xiaohongshu.Note, error) {
		return []xiaohongshu.Note{
			{ID: "recent", Title: "新笔记", Author: "作者A", LikedCount: "10", URL: "https://www.xiaohongshu.com/explore/recent"},
			{ID: "old", Title: "旧笔记", Author: "作者B", LikedCount: "10", URL: "https://www.xiaohongshu.com/explore/old"},
		}, nil
	}
	xp.fetchNoteFn = func(_ context.Context, noteURL string, _ XiaohongshuConfig) (*xiaohongshu.Note, error) {
		published := recent
		id := "recent"
		if strings.Contains(noteURL, "/old") {
			published = old
			id = "old"
		}
		return &xiaohongshu.Note{
			ID:             id,
			Title:          "标题 " + id,
			Desc:           "完整正文",
			LikedCount:     "1200",
			CollectedCount: "340",
			CommentCount:   "56",
			ShareCount:     "78",
			ViewCount:      "9000",
			PublishTime:    published,
		}, nil
	}
	if err := s.RegisterProvider(xp); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	src := source.Source{ID: "src-xhs-age", Name: "小红书", Type: "xiaohongshu", Config: `{"mode":"search","query":"AI","max_age_days":7}`, Category: "AI", Enabled: 1}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil {
		t.Fatalf("RunSource: %v", err)
	}
	if added != 1 {
		t.Fatalf("expected only recent note stored, got %d", added)
	}
	stored, err := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/recent")
	if err != nil || stored == nil {
		t.Fatalf("recent note missing: %v", err)
	}
	if stored.PublishedAt == nil || time.Since(*stored.PublishedAt) > 3*time.Hour {
		t.Fatalf("expected real publish time ~2h ago, got %v", stored.PublishedAt)
	}
	for _, want := range []string{`"liked_count":"1200"`, `"collected_count":"340"`, `"comment_count":"56"`, `"share_count":"78"`, `"view_count":"9000"`} {
		if !strings.Contains(stored.Metadata, want) {
			t.Fatalf("metadata missing %s: %s", want, stored.Metadata)
		}
	}
	if old, _ := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/old"); old != nil {
		t.Fatalf("old note should be filtered by max_age_days")
	}
}

func TestXiaohongshuProviderRepairsPartialCardItemOnNextRun(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	xp := NewXiaohongshuProvider(s)
	xp.detailPause = 0
	failDetail := true
	detailCalls := 0
	published := time.Now().Add(-time.Hour).UnixMilli()

	xp.fetchFn = func(_ context.Context, _ source.Source, _ XiaohongshuConfig) ([]xiaohongshu.Note, error) {
		return []xiaohongshu.Note{{
			ID:         "repair1",
			Title:      "卡片标题",
			Author:     "作者",
			LikedCount: "88",
			URL:        "https://www.xiaohongshu.com/explore/repair1?xsec_token=tok",
		}}, nil
	}
	xp.fetchNoteFn = func(_ context.Context, _ string, _ XiaohongshuConfig) (*xiaohongshu.Note, error) {
		detailCalls++
		if failDetail {
			return nil, errors.New("detail timed out")
		}
		return &xiaohongshu.Note{
			ID:             "repair1",
			Title:          "卡片标题",
			Desc:           "修复后的完整正文",
			Author:         "作者",
			LikedCount:     "88",
			CollectedCount: "12",
			CommentCount:   "3",
			ShareCount:     "1",
			ViewCount:      "500",
			PublishTime:    published,
			Images:         []string{"https://img.example.com/a.jpg"},
		}, nil
	}
	if err := s.RegisterProvider(xp); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	src := source.Source{ID: "src-xhs-repair", Name: "小红书", Type: "xiaohongshu", Config: `{"mode":"search","query":"AI"}`, Category: "AI", Enabled: 1}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil || added != 1 {
		t.Fatalf("first run: added=%d err=%v", added, err)
	}
	stored, err := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/repair1")
	if err != nil || stored == nil {
		t.Fatalf("stored item missing: %v", err)
	}
	if !strings.Contains(stored.Metadata, `"detail_fetched":false`) {
		t.Fatalf("expected detail_fetched=false after failed detail, got %s", stored.Metadata)
	}
	if strings.Contains(stored.Content, "修复后的完整正文") {
		t.Fatalf("unexpected full body before repair: %s", stored.Content)
	}

	failDetail = false
	added2, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil || added2 != 0 {
		t.Fatalf("second run: added=%d err=%v", added2, err)
	}
	if detailCalls != 2 {
		t.Fatalf("expected detail retry on second run, calls=%d", detailCalls)
	}
	repaired, err := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/repair1")
	if err != nil || repaired == nil {
		t.Fatalf("repaired item missing: %v", err)
	}
	if !strings.Contains(repaired.Content, "修复后的完整正文") || !strings.Contains(repaired.Content, "https://img.example.com/a.jpg") {
		t.Fatalf("expected repaired full body, got: %s", repaired.Content)
	}
	if !strings.Contains(repaired.Metadata, `"detail_fetched":true`) || !strings.Contains(repaired.Metadata, `"publish_time"`) {
		t.Fatalf("expected repaired metadata, got: %s", repaired.Metadata)
	}
	if repaired.PublishedAt == nil || time.Since(*repaired.PublishedAt) > 3*time.Hour {
		t.Fatalf("expected publish time repaired, got %v", repaired.PublishedAt)
	}
}
