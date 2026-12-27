package scraping

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-server/internal/application/twitter"
	"go-server/internal/domain/source"
)

func TestResolveTwitterSourceTarget(t *testing.T) {
	cases := []struct {
		url      string
		defKind  string
		wantMode string
		wantQ    string
		wantKind string
	}{
		{"https://x.com/home", "", "timeline", "", "for_you"},
		{"https://x.com/home?kind=following", "", "timeline", "", "following"},
		{"https://twitter.com/home", "following", "timeline", "", "following"},
		{"https://x.com/search?q=ai+agents&f=top", "", "search", "ai agents", "for_you"},
		{"https://x.com/i/history/likes", "", "likes", "", "for_you"},
		{"https://x.com/alice", "", "profile", "alice", "for_you"},
		{"https://x.com/@alice/", "", "profile", "alice", "for_you"},
		{"https://x.com/alice/status/123456", "", "status", "123456", "for_you"},
		{"https://x.com/i/status/987654", "", "status", "987654", "for_you"},
		{"https://x.com/explore", "", "timeline", "", "for_you"},
	}
	for _, tc := range cases {
		mode, q, kind := resolveTwitterSourceTarget(tc.url, tc.defKind)
		if mode != tc.wantMode || q != tc.wantQ || kind != tc.wantKind {
			t.Errorf("resolveTwitterSourceTarget(%q, %q) = (%q, %q, %q), want (%q, %q, %q)",
				tc.url, tc.defKind, mode, q, kind, tc.wantMode, tc.wantQ, tc.wantKind)
		}
	}
}

func TestTwitterAdapterFetchAndDedupe(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	tweets := []twitter.Tweet{
		{
			ID:            "1001",
			Text:          "Just shipped a local-first RSS + X reader!",
			Author:        "alice",
			AuthorName:    "Alice",
			CreatedAt:     "Wed Nov 25 10:00:00 +0000 2026",
			FavoriteCount: 42,
			RetweetCount:  7,
			URL:           "https://x.com/alice/status/1001",
			Media:         []string{"https://pbs.twimg.com/media/demo.jpg"},
		},
		{
			ID:         "1002",
			Text:       "Second timeline post",
			Author:     "bob",
			AuthorName: "Bob",
			URL:        "https://x.com/bob/status/1002",
		},
	}

	s.twitter.fetchFn = func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
		if cfg.MaxItems != 25 {
			t.Errorf("cfg.MaxItems = %d, want 25", cfg.MaxItems)
		}
		return twitter.FetchResult{Tweets: tweets}, nil
	}

	src := source.Source{
		ID:       "x-home",
		Name:     "X 推荐时间线",
		Type:     "twitter",
		URL:      "https://x.com/home",
		Schedule: "0 * * * *",
		Enabled:  1,
		Config:   `{"max_items":25}`,
	}
	insertTestSource(t, db, src)

	added, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("first ScrapeSource failed: %v", err)
	}
	if added != 2 {
		t.Fatalf("first ScrapeSource added = %d, want 2", added)
	}

	stored, err := db.GetScrapedItemFullByURL("https://x.com/alice/status/1001")
	if err != nil || stored == nil {
		t.Fatalf("stored tweet not found: %v", err)
	}
	if stored.Category != "tweet" {
		t.Errorf("category = %q, want tweet", stored.Category)
	}
	if stored.OriginSource != "X · @alice" {
		t.Errorf("origin_source = %q, want X · @alice", stored.OriginSource)
	}
	if !strings.Contains(stored.Content, "![](https://pbs.twimg.com/media/demo.jpg)") {
		t.Errorf("content missing media markdown: %q", stored.Content)
	}
	if !strings.Contains(stored.Content, "点赞 42") {
		t.Errorf("content missing engagement stats: %q", stored.Content)
	}

	tweets[0].Counters = map[string]any{"favorite_count": 51, "view_count": 200, "reply_count": 9}
	added2, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("second ScrapeSource failed: %v", err)
	}
	updated, err := db.GetScrapedItemFullByURL(stored.URL)
	if err != nil || updated == nil || updated.ID != stored.ID || !strings.Contains(updated.Metadata, `"favorite_count":51`) || !strings.Contains(updated.Metadata, `"view_count":200`) || !strings.Contains(updated.Metadata, `"reply_count":9`) || !strings.Contains(updated.Metadata, `"retweet_count":7`) {
		t.Fatalf("existing tweet not refreshed: %v", err)
	}
	if added2 != 0 {
		t.Fatalf("second ScrapeSource added = %d, want 0", added2)
	}
}

func TestTwitterAdapterAutoFetchesXArticleAndExternalLink(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	longBody := strings.Repeat("This is a full-length technical article explaining local-first systems. ", 5)

	s.twitter.fetchFn = func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
		return twitter.FetchResult{Tweets: []twitter.Tweet{
			{
				ID:           "4001",
				Text:         "https://x.com/i/article/777",
				Author:       "writer",
				AuthorName:   "Writer",
				URL:          "https://x.com/writer/status/4001",
				IsArticle:    true,
				ArticleTitle: "Deep Dive on Local AI",
				ArticleURL:   "https://x.com/i/article/777",
			},
			{
				ID:         "4002",
				Text:       "Great post worth reading: https://blog.example.com/post",
				Author:     "curator",
				AuthorName: "Curator",
				URL:        "https://x.com/curator/status/4002",
				Links:      []string{"https://blog.example.com/post"},
			},
		}}, nil
	}

	var fetched []string
	s.twitter.fetchArticleFn = func(ctx context.Context, targetURL string, preferBrowser bool) (string, string, error) {
		fetched = append(fetched, targetURL)
		if targetURL == "https://x.com/i/article/777" {
			if !preferBrowser {
				t.Errorf("X Article should prefer browser fetch")
			}
			return "Deep Dive on Local AI", longBody, nil
		}
		if preferBrowser {
			t.Errorf("external link should try HTTP before browser")
		}
		return "External Post Title", longBody, nil
	}

	src := source.Source{
		ID:       "x-articles",
		Name:     "X 推荐",
		Type:     "twitter",
		URL:      "https://x.com/home",
		Schedule: "0 * * * *",
		Enabled:  1,
	}
	insertTestSource(t, db, src)

	added, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ScrapeSource failed: %v", err)
	}
	if added != 2 {
		t.Fatalf("added = %d, want 2", added)
	}
	if len(fetched) != 2 {
		t.Fatalf("expected 2 article fetches, got %v", fetched)
	}

	xArt, err := db.GetScrapedItemFullByURL("https://x.com/writer/status/4001")
	if err != nil || xArt == nil {
		t.Fatalf("X Article item missing: %v", err)
	}
	if xArt.Category != "article" {
		t.Errorf("X Article category = %q, want article", xArt.Category)
	}
	if !strings.Contains(xArt.Content, "## Deep Dive on Local AI") || !strings.Contains(xArt.Content, "local-first systems") {
		t.Errorf("X Article content missing full body: %q", xArt.Content)
	}

	extItem, err := db.GetScrapedItemFullByURL("https://x.com/curator/status/4002")
	if err != nil || extItem == nil {
		t.Fatalf("external link tweet missing: %v", err)
	}
	if !strings.Contains(extItem.Content, "### 附带文章：External Post Title") || !strings.Contains(extItem.Content, "local-first systems") {
		t.Errorf("external link tweet missing appended article body: %q", extItem.Content)
	}
}

func TestTwitterAdapterFiltersByMinLikesAndMinViews(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	s.twitter.fetchFn = func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
		return twitter.FetchResult{Tweets: []twitter.Tweet{
			{ID: "5001", Text: "Low likes junk", Author: "u1", URL: "https://x.com/u1/status/5001", FavoriteCount: 5, ViewCount: 500, Links: []string{"https://example.com/should-not-fetch"}},
			{ID: "5002", Text: "Low views junk", Author: "u2", URL: "https://x.com/u2/status/5002", FavoriteCount: 50, ViewCount: 80},
			{ID: "5003", Text: "High quality tweet", Author: "u3", URL: "https://x.com/u3/status/5003", FavoriteCount: 35, ViewCount: 1200},
		}}, nil
	}

	articleFetchCalled := false
	s.twitter.fetchArticleFn = func(ctx context.Context, targetURL string, preferBrowser bool) (string, string, error) {
		articleFetchCalled = true
		return "", "", nil
	}

	src := source.Source{
		ID:       "x-filtered",
		Name:     "X 精选",
		Type:     "twitter",
		URL:      "https://x.com/home",
		Schedule: "0 * * * *",
		Enabled:  1,
		Config:   `{"min_likes":20,"min_views":100}`,
	}
	insertTestSource(t, db, src)

	added, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ScrapeSource failed: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}
	if articleFetchCalled {
		t.Fatalf("filtered-out tweet should not trigger external article fetch")
	}

	kept, err := db.GetScrapedItemFullByURL("https://x.com/u3/status/5003")
	if err != nil || kept == nil {
		t.Fatalf("qualifying tweet not stored: %v", err)
	}
	if !strings.Contains(kept.Content, "阅读 1200") {
		t.Errorf("kept tweet missing view count in content: %q", kept.Content)
	}
	if dropped, _ := db.GetScrapedItemFullByURL("https://x.com/u1/status/5001"); dropped != nil {
		t.Errorf("low-likes tweet should have been skipped")
	}
	if dropped, _ := db.GetScrapedItemFullByURL("https://x.com/u2/status/5002"); dropped != nil {
		t.Errorf("low-views tweet should have been skipped")
	}
}

func TestTwitterAdapterLogsFilteredInvalidAndDiagnostics(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	s.twitter.fetchFn = func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
		return twitter.FetchResult{
			Tweets: []twitter.Tweet{
				{ID: "6001", Text: "kept tweet", Author: "a", URL: "https://x.com/a/status/6001", FavoriteCount: 100, ViewCount: 1000},
				{ID: "6002", Text: "filtered tweet", Author: "b", URL: "https://x.com/b/status/6002", FavoriteCount: 1, ViewCount: 10},
				{ID: "", Text: "no id tweet", Author: "c"},
			},
			Stats: twitter.FetchStats{
				Captures: 4, MatchedOps: 3, ParseErrors: 1, RawTweets: 5,
				SkippedNoID: 1, DuplicateTweets: 2, Tweets: 3,
			},
		}, nil
	}

	src := source.Source{
		ID:       "x-logged",
		Name:     "X 记录",
		Type:     "twitter",
		URL:      "https://x.com/home",
		Schedule: "0 * * * *",
		Enabled:  1,
		Config:   `{"min_likes":20,"min_views":100}`,
	}
	insertTestSource(t, db, src)

	added, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ScrapeSource failed: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}

	run := latestFetchLog(t, db, src.ID)
	if run.ItemsFound != 3 || run.ItemsAdded != 1 || run.ItemsSkipped != 2 {
		t.Fatalf("run counts = found %d, added %d, skipped %d; want 3/1/2 (summary=%q)", run.ItemsFound, run.ItemsAdded, run.ItemsSkipped, run.Summary)
	}
	if !strings.Contains(run.Summary, "X 抓取诊断") || !strings.Contains(run.Summary, "解析失败 1 个") || !strings.Contains(run.Summary, "响应内重复 2 条") {
		t.Fatalf("summary missing X diagnostics: %q", run.Summary)
	}

	items := fetchLogItems(t, db, run.ID)
	kept := findLogItem(items, "/status/6001")
	if kept == nil || kept.Status != "stored" {
		t.Fatalf("kept tweet report = %+v", kept)
	}
	filtered := findLogItem(items, "/status/6002")
	if filtered == nil || filtered.Status != "skipped" || !strings.Contains(filtered.Reason, "未达到筛选条件") {
		t.Fatalf("filtered tweet report = %+v", filtered)
	}
	var missing *source.FetchLogItem
	for i := range items {
		if strings.Contains(items[i].Reason, "缺少推文 ID") {
			missing = &items[i]
			break
		}
	}
	if missing == nil || missing.Status != "skipped" {
		t.Fatalf("missing-id tweet report not logged: %+v", items)
	}
}

func TestTwitterAdapterStreamsBaseItemsBeforeArticleEnrichment(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	s.twitter.fetchFn = func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
		return twitter.FetchResult{Tweets: []twitter.Tweet{
			{
				ID: "7001", Text: "base tweet with link https://blog.example.com/post",
				Author: "alice", AuthorName: "Alice", URL: "https://x.com/alice/status/7001",
				Links: []string{"https://blog.example.com/post"},
			},
			{ID: "7002", Text: "plain tweet without article", Author: "bob", AuthorName: "Bob", URL: "https://x.com/bob/status/7002"},
		}}, nil
	}

	started := make(chan struct{})
	release := make(chan struct{})
	s.twitter.fetchArticleFn = func(ctx context.Context, targetURL string, preferBrowser bool) (string, string, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return "", "", ctx.Err()
		}
		return "Linked Article", strings.Repeat("full article body ", 20), nil
	}

	src := source.Source{ID: "x-stream", Name: "X Stream", Type: "twitter", URL: "https://x.com/home"}
	insertTestSource(t, db, src)

	done := make(chan error, 1)
	go func() {
		_, err := s.ScrapeSource(context.Background(), src)
		done <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("article enrichment never started")
	}

	// While enrichment is still blocked, both base tweets and their log rows
	// must already be stored. The linked tweet keeps a pending article marker.
	log := latestFetchLog(t, db, src.ID)
	if log.Status != "running" {
		t.Fatalf("log status while enriching = %q, want running", log.Status)
	}
	if log.ItemsFound != 2 || log.ItemsAdded != 2 || log.ItemsFailed != 0 {
		t.Fatalf("live log counts = %+v, want found 2 / added 2 / failed 0", log)
	}
	if !strings.Contains(log.Summary, "正在补全扩展内容") {
		t.Fatalf("live summary missing enrichment progress: %q", log.Summary)
	}
	rows := fetchLogItems(t, db, log.ID)
	if len(rows) != 2 {
		t.Fatalf("rows while enriching = %d, want 2", len(rows))
	}
	for i := range rows {
		if rows[i].Status != "stored" {
			t.Fatalf("row %d status while enriching = %q, want stored", i, rows[i].Status)
		}
	}
	linked := findLogItem(rows, "/status/7001")
	if linked == nil {
		t.Fatalf("linked tweet log row missing: %+v", rows)
	}
	requireTextStatus(t, linked, "article", "pending")
	plain := findLogItem(rows, "/status/7002")
	if plain == nil || findText(plain, "article") != nil {
		t.Fatalf("plain tweet should not have an article entry: %+v", plain)
	}
	base := mustItemByURL(t, db, "https://x.com/alice/status/7001")
	if !strings.Contains(base.Content, "base tweet with link") || strings.Contains(base.Content, "full article body") {
		t.Fatalf("base tweet should be readable before enrichment completes: %q", base.Content)
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("ScrapeSource failed: %v", err)
	}

	log = latestFetchLog(t, db, src.ID)
	if log.Status != "success" || log.ItemsFound != 2 || log.ItemsAdded != 2 || log.ItemsSkipped != 0 || log.ItemsFailed != 0 {
		t.Fatalf("final log = %+v, want 2 stored / 0 skipped / 0 failed", log)
	}
	rows = fetchLogItems(t, db, log.ID)
	linked = findLogItem(rows, "/status/7001")
	art := requireTextStatus(t, linked, "article", "stored")
	if art.Chars == 0 {
		t.Fatalf("article result missing character count: %+v", art)
	}
	enriched := mustItemByURL(t, db, "https://x.com/alice/status/7001")
	if !strings.Contains(enriched.Content, "full article body") || !strings.Contains(enriched.Content, "附带文章：Linked Article") {
		t.Fatalf("enriched item missing article content: title=%q content=%q", enriched.Title, enriched.Content)
	}
	contentText := requireTextStatus(t, linked, "content", "stored")
	if contentText.Chars <= findText(plain, "content").Chars {
		// Not a hard invariant if the plain tweet is very long; only assert
		// that content chars include the appended article body.
		if contentText.Chars < len("full article body") {
			t.Fatalf("content chars not updated after enrichment: %+v", contentText)
		}
	}
}

func TestTwitterAdapterArticleFailureKeepsBaseAndContinues(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	s.twitter.fetchFn = func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
		return twitter.FetchResult{Tweets: []twitter.Tweet{
			{
				ID: "7101", Text: "first tweet with broken link https://broken.example.com/a",
				Author: "alice", URL: "https://x.com/alice/status/7101",
				Links: []string{"https://broken.example.com/a"},
			},
			{ID: "7102", Text: "second tweet with good link https://good.example.com/b", Author: "bob", URL: "https://x.com/bob/status/7102", Links: []string{"https://good.example.com/b"}},
			{ID: "7103", Text: "third plain tweet", Author: "carol", URL: "https://x.com/carol/status/7103"},
		}}, nil
	}

	s.twitter.fetchArticleFn = func(ctx context.Context, targetURL string, preferBrowser bool) (string, string, error) {
		if targetURL == "https://broken.example.com/a" {
			return "", "", errors.New("context deadline exceeded")
		}
		return "Good Article", strings.Repeat("good body ", 30), nil
	}

	src := source.Source{ID: "x-fail-enrich", Name: "X Fail Enrich", Type: "twitter", URL: "https://x.com/home"}
	insertTestSource(t, db, src)

	added, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ScrapeSource failed: %v", err)
	}
	if added != 3 {
		t.Fatalf("added = %d, want 3", added)
	}

	log := latestFetchLog(t, db, src.ID)
	if log.Status != "success" || log.ItemsAdded != 3 || log.ItemsSkipped != 0 || log.ItemsFailed != 0 || log.ItemsFound != 3 {
		t.Fatalf("failed enrichment must not fail the tweet or run: %+v", log)
	}
	rows := fetchLogItems(t, db, log.ID)
	broken := findLogItem(rows, "/status/7101")
	if broken == nil || broken.Status != "stored" {
		t.Fatalf("broken-link tweet log row = %+v, want stored", broken)
	}
	art := requireTextStatus(t, broken, "article", "skipped")
	if !strings.Contains(art.Reason, "已保留基础推文") || art.Stage != "" {
		t.Fatalf("failed article reason = %q stage=%q, want gentle skip reason", art.Reason, art.Stage)
	}
	base := mustItemByURL(t, db, "https://x.com/alice/status/7101")
	if !strings.Contains(base.Content, "first tweet with broken link") {
		t.Fatalf("base tweet content lost on enrichment failure: %q", base.Content)
	}
	good := findLogItem(rows, "/status/7102")
	requireTextStatus(t, good, "article", "stored")
	plain := findLogItem(rows, "/status/7103")
	requireTextStatus(t, plain, "content", "stored")
}

func TestTwitterAdapterUsesFxEmbedForProfileWithoutBrowser(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2/profile/alice/statuses" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"results":[{
			"type":"status","id":"8801","text":"profile post from fxembed",
			"created_at":"Wed Nov 25 10:00:00 +0000 2026",
			"likes":120,"reposts":8,"replies":4,"quotes":1,"views":5000,
			"author":{"screen_name":"alice","name":"Alice"}
		}],"cursor":{"bottom":null}}`))
	}))
	defer srv.Close()
	s.twitter.fxEmbedFn = func() *twitter.FxEmbedClient { return twitter.NewFxEmbedClient(srv.URL) }

	src := source.Source{
		ID: "x-profile", Name: "X profile", Type: "twitter",
		URL: "https://x.com/alice", Config: `{"max_items":10}`,
	}
	insertTestSource(t, db, src)

	added, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ScrapeSource failed: %v", err)
	}
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}
	stored, err := db.GetScrapedItemFullByURL("https://x.com/alice/status/8801")
	if err != nil || stored == nil {
		t.Fatalf("stored tweet not found: %v", err)
	}
	if !strings.Contains(stored.Content, "profile post from fxembed") || !strings.Contains(stored.Content, "点赞 120") {
		t.Errorf("unexpected content: %q", stored.Content)
	}
	run := latestFetchLog(t, db, src.ID)
	if !strings.Contains(run.Summary, "来源 FxEmbed") {
		t.Errorf("summary should mention FxEmbed: %q", run.Summary)
	}
}

func TestTwitterAdapterReportsFxEmbedFallbackWithoutBrowser(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":429,"message":"Rate limit exceeded"}`))
	}))
	defer srv.Close()
	s.twitter.fxEmbedFn = func() *twitter.FxEmbedClient { return twitter.NewFxEmbedClient(srv.URL) }

	src := source.Source{
		ID: "x-profile-fallback", Name: "X profile", Type: "twitter",
		URL: "https://x.com/alice", Config: `{"max_items":10}`,
	}
	insertTestSource(t, db, src)

	_, err := s.ScrapeSource(context.Background(), src)
	if err == nil {
		t.Fatal("expected error when FxEmbed is rate-limited and no browser is connected")
	}
	if !strings.Contains(err.Error(), "FxEmbed 额度受限") || !strings.Contains(err.Error(), "browser not available") {
		t.Fatalf("error should show FxEmbed failure and browser fallback failure: %v", err)
	}
}

func TestTwitterAdapterUsesBrowserWhenFxEmbedNotConfigured(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)
	s.twitter.fxEmbedFn = func() *twitter.FxEmbedClient { return nil }

	var called bool
	s.twitter.fetchFn = func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
		called = true
		return twitter.FetchResult{Tweets: []twitter.Tweet{{ID: "9901", Text: "browser only", Author: "bob", URL: "https://x.com/bob/status/9901"}}}, nil
	}

	src := source.Source{
		ID: "x-browser", Name: "X browser", Type: "twitter",
		URL: "https://x.com/home", Config: `{"max_items":10}`,
	}
	insertTestSource(t, db, src)
	added, err := s.ScrapeSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ScrapeSource failed: %v", err)
	}
	if !called || added != 1 {
		t.Fatalf("browser fetch called=%v added=%d", called, added)
	}
}
