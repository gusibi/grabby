package scraping

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	"go-server/internal/application/render"
	"go-server/internal/application/twitter"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/infrastructure/sqlite"
)

const (
	defaultTwitterMaxItems          = 40
	defaultTwitterMaxArticleFetches = 8
	defaultTwitterFetchTimeout      = 120 * time.Second
	defaultTwitterArticleTimeout    = 60 * time.Second
	minArticleBodyRunes             = 200
)

// TwitterConfig controls a twitter subscription source (stored in source.Config JSON).
type TwitterConfig struct {
	Kind              string `json:"kind,omitempty"`                // "for_you" (default) or "following"
	Browser           string `json:"browser,omitempty"`             // optional target browser name
	MaxItems          int    `json:"max_items,omitempty"`           // default 40
	ScrollRounds      int    `json:"scroll_rounds,omitempty"`       // default 6
	MaxArticleFetches int    `json:"max_article_fetches,omitempty"` // default 8; caps per-run full-article fetches
	MinLikes          int    `json:"min_likes,omitempty"`           // minimum favorite_count required to store
	MinViews          int    `json:"min_views,omitempty"`           // minimum view_count required to store
}

// TwitterAdapter fetches X/Twitter timeline, search, or likes via the connected
// browser extension and converts each tweet into a ScrapedItem for the reader
// and AI analysis pipeline.
type TwitterAdapter struct {
	scraper *Scraper
	// fetchFn allows tests to stub the twitter fetch.
	fetchFn func(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error)
	// fetchArticleFn allows tests to stub full-article extraction (for X Articles and external links).
	fetchArticleFn func(ctx context.Context, targetURL string, preferBrowser bool) (title string, body string, err error)
	// fxEmbedFn resolves the configured free FxEmbed/FxTwitter API client.
	// Tests override it to point at an httptest server.
	fxEmbedFn func() *twitter.FxEmbedClient
}

func NewTwitterAdapter(s *Scraper) *TwitterAdapter {
	a := &TwitterAdapter{scraper: s}
	a.fetchFn = a.fetchFromBrowser
	a.fetchArticleFn = a.fetchArticleContent
	a.fxEmbedFn = twitter.ConfiguredFxEmbed
	return a
}

func (a *TwitterAdapter) Type() string { return "twitter" }

func (a *TwitterAdapter) Fetch(ctx context.Context, src source.Source) ([]item.ScrapedItem, error) {
	items, _, err := a.FetchWithReports(ctx, src)
	return items, err
}

func (a *TwitterAdapter) FetchWithReports(ctx context.Context, src source.Source) ([]item.ScrapedItem, []ItemReport, error) {
	items, reports, _, err := a.FetchWithReportsAndNote(ctx, src)
	return items, reports, err
}

// FetchWithReportsAndNote returns the per-item reports plus a one-line
// diagnostic note about how many intercepted responses were parsed, so the
// fetch log explains runs that discovered tweets but stored none.
func (a *TwitterAdapter) FetchWithReportsAndNote(ctx context.Context, src source.Source) ([]item.ScrapedItem, []ItemReport, string, error) {
	sink := &memoryItemSink{}
	_, note, err := a.FetchStreaming(ctx, src, sink)
	if err != nil {
		return nil, nil, "", err
	}
	return sink.items, sink.reports, note, nil
}

type twitterEnrichment struct {
	itemID        int64
	logItemID     int64
	tweet         twitter.Tweet
	tweetURL      string
	targetURL     string
	preferBrowser bool
	source        string
	category      string
	itemCategory  string
	counters      map[string]any
	rep           ItemReport
}

// FetchStreaming writes each tweet as soon as it is understood, then enriches
// eligible items with X Article / external-link bodies. Enrichment updates the
// already-stored base item and its fetch-log row in place; a failure or timeout
// only marks the optional article text as skipped and never rolls back the
// tweet or blocks later items.
func (a *TwitterAdapter) FetchStreaming(ctx context.Context, src source.Source, sink itemSink) (int, string, error) {
	cfg := parseTwitterConfig(src.Config)

	fetchCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		fetchCtx, cancel = context.WithTimeout(ctx, defaultTwitterFetchTimeout)
	}
	fetched, err := a.fetchFn(fetchCtx, src, cfg)
	if cancel != nil {
		cancel()
	}
	if err != nil {
		return 0, "", err
	}

	tweets := fetched.Tweets
	note := twitterStatsNote(fetched.Stats)
	sink.SetSummaryHint(note)
	sink.Progress(fmt.Sprintf("已拉取到 %d 条推文，正在逐条写入并补全内容…", len(tweets)))

	category := strings.TrimSpace(src.DefaultCategory)
	if category == "" || category == "auto" {
		category = "tweet"
	}

	keptForArchive := make([]twitter.Tweet, 0, len(tweets))
	seen := make(map[string]struct{}, len(tweets))
	enrichments := make([]*twitterEnrichment, 0)
	articleFetches := 0
	added := 0
	found := 0

	for _, t := range tweets {
		title := formatTweetTitle(t)
		tweetURL := normalizeTweetURL(t)
		if tweetURL == "" {
			sink.EmitReport(ItemReport{
				Title:    title,
				Category: category,
				Status:   "skipped",
				Reason:   "缺少推文 ID 或链接，无法入库",
			})
			found++
			continue
		}
		if _, dup := seen[tweetURL]; dup {
			sink.EmitReport(ItemReport{
				Title:    title,
				URL:      tweetURL,
				Category: category,
				Status:   "skipped",
				Reason:   "重复推文（本轮抓取中已出现）",
			})
			found++
			continue
		}
		seen[tweetURL] = struct{}{}

		counters := t.Counters
		if counters == nil {
			counters = map[string]any{"view_count": t.ViewCount, "favorite_count": t.FavoriteCount, "reply_count": t.ReplyCount, "retweet_count": t.RetweetCount, "quote_count": t.QuoteCount}
		}

		// Skip tweets already stored in the library so periodic timeline polling
		// does not re-trigger AI analysis on the same tweets.
		if a.scraper != nil && a.scraper.db != nil {
			if existing, err := a.scraper.db.GetScrapedItemFullByURL(tweetURL); err == nil && existing != nil {
				if err := a.scraper.db.PatchItemCounters(existing.ID, counters); err != nil && a.scraper.logger != nil {
					a.scraper.logger.Warn("failed to patch existing tweet counters", zap.Int64("item_id", existing.ID), zap.Error(err))
				}
				if tweetFilterReason(t, cfg) == "" {
					keptForArchive = append(keptForArchive, t)
				}
				sink.EmitReport(ItemReport{
					ItemID:   existing.ID,
					Title:    firstNonEmpty(existing.Title, title),
					URL:      tweetURL,
					Category: firstNonEmpty(existing.Category, category),
					Status:   "kept_existing",
					Reason:   "推文已存在，保留已有内容",
					Texts: []source.FetchTextResult{{
						Kind:   "content",
						Status: "kept_existing",
						Source: "twitter_timeline",
						URL:    tweetURL,
						Chars:  utf8.RuneCountInString(existing.Content),
					}},
				})
				found++
				continue
			}
		}
		if reason := tweetFilterReason(t, cfg); reason != "" {
			sink.EmitReport(ItemReport{
				Title:    title,
				URL:      tweetURL,
				Category: category,
				Status:   "skipped",
				Reason:   reason,
			})
			found++
			continue
		}

		keptForArchive = append(keptForArchive, t)

		itemCategory := category
		if t.IsArticle && (strings.TrimSpace(src.DefaultCategory) == "" || src.DefaultCategory == "auto") {
			itemCategory = "article"
		}

		// X Article bodies already present in the GraphQL response need no
		// browser round-trip.
		inlineTitle, inlineBody, inlineURL := "", "", ""
		if t.IsArticle && utf8.RuneCountInString(strings.TrimSpace(t.ArticleText)) >= minArticleBodyRunes {
			inlineTitle = t.ArticleTitle
			inlineBody = strings.TrimSpace(t.ArticleText)
			inlineURL = firstNonEmpty(t.ArticleURL, tweetURL)
		}

		baseItem, itemTitle := buildTwitterScrapedItem(src, t, tweetURL, itemCategory, counters, inlineTitle, inlineBody, inlineURL)
		texts := []source.FetchTextResult{{
			Kind:   "content",
			Status: "stored",
			Source: "twitter_timeline",
			URL:    tweetURL,
			Chars:  utf8.RuneCountInString(baseItem.Content),
		}}

		var job *twitterEnrichment
		if t.IsArticle {
			if inlineBody == "" && articleFetches < cfg.MaxArticleFetches {
				articleFetches++
				targetURL := firstNonEmpty(t.ArticleURL, tweetURL)
				job = &twitterEnrichment{
					tweet: t, tweetURL: tweetURL, targetURL: targetURL, preferBrowser: true,
					source: "x_article_browser", category: category, itemCategory: itemCategory, counters: counters,
				}
				texts = append(texts, source.FetchTextResult{
					Kind: "article", Status: "pending", Source: "x_article_browser",
					URL: targetURL, Reason: "正在获取扩展内容",
				})
			}
		} else if len(t.Links) > 0 && articleFetches < cfg.MaxArticleFetches {
			articleFetches++
			extURL := t.Links[0]
			job = &twitterEnrichment{
				tweet: t, tweetURL: tweetURL, targetURL: extURL, preferBrowser: false,
				source: "linked_article", category: category, itemCategory: itemCategory, counters: counters,
			}
			texts = append(texts, source.FetchTextResult{
				Kind: "article", Status: "pending", Source: "linked_article",
				URL: extURL, Reason: "正在获取扩展内容",
			})
		}

		rep := ItemReport{
			Title:    itemTitle,
			URL:      tweetURL,
			Category: itemCategory,
			Status:   "stored",
			Texts:    texts,
		}
		itemID, logID, wasAdded := sink.Emit(baseItem, rep)
		if wasAdded {
			added++
		}
		found++
		if job != nil && itemID > 0 {
			job.itemID = itemID
			job.logItemID = logID
			job.rep = rep
			enrichments = append(enrichments, job)
		}
	}

	a.archiveTweets(keptForArchive, twitterArchiveSource(src.URL))

	total := len(enrichments)
	for i, job := range enrichments {
		remaining := total - i - 1
		sink.Progress(fmt.Sprintf("已获取 %d 条推文，正在补全扩展内容（%d/%d，剩余 %d 篇）…", found, i+1, total, remaining))

		artCtx, artCancel := context.WithTimeout(ctx, defaultTwitterArticleTimeout)
		artTitle, artBody, artErr := a.fetchArticleFn(artCtx, job.targetURL, job.preferBrowser)
		artCancel()

		rep := job.rep
		if artErr == nil && utf8.RuneCountInString(strings.TrimSpace(artBody)) >= minArticleBodyRunes {
			enriched, enrichedTitle := buildTwitterScrapedItem(src, job.tweet, job.tweetURL, job.itemCategory, job.counters, artTitle, artBody, job.targetURL)
			rep.Title = enrichedTitle
			rep.Texts = replaceEnrichmentTexts(rep.Texts, "stored", job.source, job.targetURL, "",
				utf8.RuneCountInString(strings.TrimSpace(artBody)), utf8.RuneCountInString(enriched.Content))
			sink.Update(job.itemID, job.logItemID, &enriched, rep)
		} else {
			reason := "扩展内容正文不足 200 字，已保留基础推文"
			if artErr != nil {
				reason = "扩展内容获取失败，已保留基础推文：" + artErr.Error()
			}
			rep.Texts = replaceEnrichmentTexts(rep.Texts, "skipped", job.source, job.targetURL, reason, 0, 0)
			sink.Update(job.itemID, job.logItemID, nil, rep)
		}
	}
	if total > 0 {
		sink.Progress(fmt.Sprintf("已获取 %d 条推文，扩展内容处理完成", found))
	}
	return added, note, nil
}

func replaceEnrichmentTexts(texts []source.FetchTextResult, status, sourceName, targetURL, reason string, articleChars, contentChars int) []source.FetchTextResult {
	out := append([]source.FetchTextResult(nil), texts...)
	for i := range out {
		if out[i].Kind == "article" {
			out[i].Status = status
			out[i].Source = sourceName
			out[i].URL = targetURL
			out[i].Chars = articleChars
			out[i].Reason = reason
			out[i].Stage = ""
		}
		if contentChars > 0 && out[i].Kind == "content" {
			out[i].Chars = contentChars
		}
	}
	return out
}

func buildTwitterScrapedItem(src source.Source, t twitter.Tweet, tweetURL, itemCategory string, counters map[string]any, articleTitle, articleBody, articleURL string) (item.ScrapedItem, string) {
	if t.IsArticle && articleTitle != "" && t.ArticleTitle == "" {
		t.ArticleTitle = articleTitle
	}
	title := formatTweetTitle(t)
	content := formatTweetMarkdown(t, articleTitle, articleBody, articleURL)
	summarySrc := strings.TrimSpace(t.Text)
	if t.IsArticle && articleBody != "" {
		summarySrc = firstNonEmpty(articleTitle, t.ArticleTitle) + " — " + articleBody
	}
	summary := truncateSummary(summarySrc, 240)
	pub := parseTweetTime(t.CreatedAt)
	origin := "X (Twitter)"
	if t.Author != "" {
		origin = "X · @" + t.Author
	}

	meta := map[string]any{
		"content_source": "twitter_timeline",
		"tweet_id":       t.ID,
		"author":         t.Author,
		"author_name":    t.AuthorName,
	}
	for key, value := range counters {
		meta[key] = value
	}
	if len(t.Media) > 0 {
		meta["media"] = t.Media
	}
	if t.IsArticle {
		meta["is_article"] = true
	}
	if articleURL != "" && articleBody != "" {
		meta["article_fetched"] = true
		meta["article_url"] = articleURL
	}

	return item.ScrapedItem{
		SourceID:     src.ID,
		OriginSource: origin,
		Title:        title,
		URL:          tweetURL,
		Summary:      summary,
		Content:      content,
		Category:     itemCategory,
		Tags:         t.Author,
		PublishedAt:  pub,
		Metadata:     marshalMetadata(meta),
	}, title
}

// twitterStatsNote summarizes the X intercept pipeline for the fetch log. It
// stays empty for stubbed/non-browser fetches that have no stats.
func twitterStatsNote(s twitter.FetchStats) string {
	if s.Captures == 0 && s.MatchedOps == 0 && s.RawTweets == 0 && s.Tweets == 0 && s.Provider == "" && s.FallbackReason == "" {
		return ""
	}
	var parts []string
	switch s.Provider {
	case "fxembed":
		parts = append(parts, "来源 FxEmbed")
	case "browser_fallback":
		parts = append(parts, "来源 浏览器扩展（FxEmbed 回退）")
	}
	if s.FallbackReason != "" {
		parts = append(parts, "FxEmbed 失败原因："+truncateSummary(s.FallbackReason, 120))
	}
	parts = append(parts,
		fmt.Sprintf("拦截响应 %d 个", s.Captures),
		fmt.Sprintf("匹配 %d 个", s.MatchedOps),
	)
	if s.ParseErrors > 0 {
		parts = append(parts, fmt.Sprintf("解析失败 %d 个", s.ParseErrors))
	}
	if s.TruncatedBodies > 0 {
		parts = append(parts, fmt.Sprintf("响应截断 %d 个", s.TruncatedBodies))
	}
	parts = append(parts, fmt.Sprintf("解析推文 %d 条", s.RawTweets))
	if s.SkippedNoID > 0 {
		parts = append(parts, fmt.Sprintf("缺少 ID %d 条", s.SkippedNoID))
	}
	if s.DuplicateTweets > 0 {
		parts = append(parts, fmt.Sprintf("响应内重复 %d 条", s.DuplicateTweets))
	}
	return "X 抓取诊断：" + strings.Join(parts, "，")
}

func tweetFilterReason(t twitter.Tweet, cfg TwitterConfig) string {
	var reasons []string
	if cfg.MinLikes > 0 && t.FavoriteCount < cfg.MinLikes {
		reasons = append(reasons, fmt.Sprintf("点赞 %d < %d", t.FavoriteCount, cfg.MinLikes))
	}
	if cfg.MinViews > 0 && t.ViewCount < cfg.MinViews {
		reasons = append(reasons, fmt.Sprintf("阅读 %d < %d", t.ViewCount, cfg.MinViews))
	}
	if len(reasons) == 0 {
		return ""
	}
	return "未达到筛选条件（" + strings.Join(reasons, "，") + "）"
}

func (a *TwitterAdapter) fetchArticleContent(ctx context.Context, targetURL string, preferBrowser bool) (string, string, error) {
	if preferBrowser {
		if a.scraper == nil || a.scraper.wsManager == nil {
			return "", "", fmt.Errorf("未连接浏览器扩展")
		}
		md, title, err := a.scraper.extractPageViaBrowser(ctx, targetURL)
		if err != nil {
			return "", "", err
		}
		_, body := render.ExtractFrontMatter(md)
		return strings.TrimSpace(title), strings.TrimSpace(body), nil
	}

	// External link: try fast HTTP extraction first, then fall back to browser
	// with its own timeout so an HTTP timeout does not consume the browser's
	// extraction budget.
	httpCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	res, err := ExtractWebArticleDetails(httpCtx, targetURL)
	cancel()
	if err == nil && !res.IsPDF {
		_, body := render.ExtractFrontMatter(res.Markdown)
		if utf8.RuneCountInString(strings.TrimSpace(body)) >= minArticleBodyRunes {
			return strings.TrimSpace(res.Title), strings.TrimSpace(body), nil
		}
	}
	if a.scraper != nil && a.scraper.wsManager != nil {
		md, title, berr := a.scraper.extractPageViaBrowser(ctx, targetURL)
		if berr == nil {
			_, body := render.ExtractFrontMatter(md)
			if utf8.RuneCountInString(strings.TrimSpace(body)) >= minArticleBodyRunes {
				return strings.TrimSpace(title), strings.TrimSpace(body), nil
			}
		}
		if err == nil {
			err = berr
		}
	}
	if err != nil {
		return "", "", err
	}
	return "", "", fmt.Errorf("外链正文不足 %d 字", minArticleBodyRunes)
}

func (a *TwitterAdapter) fetchFromBrowser(ctx context.Context, src source.Source, cfg TwitterConfig) (twitter.FetchResult, error) {
	fxEmbed := a.fxEmbed()
	var wm twitter.Sender
	var logger *zap.Logger
	if a.scraper != nil {
		logger = a.scraper.logger
		if a.scraper.wsManager != nil {
			wm = a.scraper.wsManager
		}
	}

	mode, query, kind := resolveTwitterSourceTarget(src.URL, cfg.Kind)
	browserOnly := mode == "timeline" || mode == "likes"
	if wm == nil && (fxEmbed == nil || browserOnly) {
		return twitter.FetchResult{}, fmt.Errorf("未连接浏览器扩展，无法抓取推特时间线")
	}

	opts := twitter.Options{
		Browser:      cfg.Browser,
		Limit:        cfg.MaxItems,
		ScrollRounds: cfg.ScrollRounds,
		FxEmbed:      fxEmbed,
	}

	switch mode {
	case "search":
		return twitter.SearchDetailed(ctx, wm, logger, query, opts)
	case "likes":
		return twitter.LikesDetailed(ctx, wm, logger, opts)
	case "profile":
		return twitter.ProfileDetailed(ctx, wm, logger, query, opts)
	case "status":
		return twitter.StatusDetailed(ctx, wm, logger, query, opts)
	default:
		return twitter.TimelineDetailed(ctx, wm, logger, kind, opts)
	}
}

func (a *TwitterAdapter) fxEmbed() *twitter.FxEmbedClient {
	if a == nil || a.fxEmbedFn == nil {
		return nil
	}
	return a.fxEmbedFn()
}

func (a *TwitterAdapter) archiveTweets(tweets []twitter.Tweet, archiveSrc string) {
	if a.scraper == nil || a.scraper.db == nil || len(tweets) == 0 {
		return
	}
	now := time.Now()
	records := make([]sqlite.TweetRecord, 0, len(tweets))
	for _, t := range tweets {
		if t.ID == "" {
			continue
		}
		records = append(records, sqlite.TweetRecord{
			ID:             t.ID,
			Text:           t.Text,
			Author:         t.Author,
			AuthorName:     t.AuthorName,
			TweetCreatedAt: t.CreatedAt,
			FavoriteCount:  t.FavoriteCount,
			RetweetCount:   t.RetweetCount,
			ReplyCount:     t.ReplyCount,
			QuoteCount:     t.QuoteCount,
			URL:            normalizeTweetURL(t),
			Media:          t.Media,
			Source:         archiveSrc,
			FetchedAt:      now,
		})
	}
	if len(records) == 0 {
		return
	}
	if err := a.scraper.db.SaveTweets(records); err != nil && a.scraper.logger != nil {
		a.scraper.logger.Warn("failed to archive tweets from subscription", zap.Error(err))
	}
}

func parseTwitterConfig(raw string) TwitterConfig {
	cfg := TwitterConfig{
		MaxItems:          defaultTwitterMaxItems,
		MaxArticleFetches: defaultTwitterMaxArticleFetches,
	}
	if strings.TrimSpace(raw) == "" {
		return cfg
	}
	_ = json.Unmarshal([]byte(raw), &cfg)
	if cfg.MaxItems <= 0 {
		cfg.MaxItems = defaultTwitterMaxItems
	}
	if cfg.MaxItems > 200 {
		cfg.MaxItems = 200
	}
	if cfg.MaxArticleFetches <= 0 {
		cfg.MaxArticleFetches = defaultTwitterMaxArticleFetches
	}
	if cfg.MaxArticleFetches > 30 {
		cfg.MaxArticleFetches = 30
	}
	return cfg
}

// resolveTwitterSourceTarget maps a user-entered X/Twitter URL into the
// adapter mode: "timeline", "search", "likes", "profile", or "status".
func resolveTwitterSourceTarget(rawURL, defaultKind string) (mode, query, kind string) {
	kind = strings.TrimSpace(defaultKind)
	if kind == "" {
		kind = "for_you"
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "timeline", "", kind
	}
	trimmedPath := strings.Trim(u.Path, "/")
	lowerPath := strings.ToLower(trimmedPath)
	switch {
	case lowerPath == "search":
		if q := strings.TrimSpace(u.Query().Get("q")); q != "" {
			return "search", q, kind
		}
	case lowerPath == "i/history/likes" || strings.HasSuffix(lowerPath, "/likes"):
		return "likes", "", kind
	}

	segments := strings.Split(trimmedPath, "/")
	for i := 0; i+1 < len(segments); i++ {
		if strings.EqualFold(segments[i], "status") && isNumericTweetID(segments[i+1]) {
			return "status", segments[i+1], kind
		}
	}
	if handle, ok := twitterProfileHandle(trimmedPath); ok {
		return "profile", handle, kind
	}

	if qKind := strings.ToLower(strings.TrimSpace(u.Query().Get("kind"))); qKind == "following" || qKind == "latest" || qKind == "for_you" {
		kind = qKind
	}
	return "timeline", "", kind
}

func isNumericTweetID(raw string) bool {
	if raw == "" || len(raw) > 20 {
		return false
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// twitterProfileHandle recognizes a single-segment profile URL such as
// https://x.com/alice, excluding X's reserved navigation routes.
func twitterProfileHandle(trimmedPath string) (string, bool) {
	if trimmedPath == "" || strings.Contains(trimmedPath, "/") {
		return "", false
	}
	handle := strings.TrimPrefix(trimmedPath, "@")
	if handle == "" || len(handle) > 15 {
		return "", false
	}
	for _, r := range handle {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return "", false
		}
	}
	switch strings.ToLower(handle) {
	case "home", "search", "explore", "notifications", "messages", "i", "settings",
		"compose", "login", "logout", "signup", "intent", "share", "tos", "privacy",
		"download", "lists", "bookmarks", "communities", "jobs", "premium", "verified", "x":
		return "", false
	}
	return handle, true
}

func twitterArchiveSource(rawURL string) string {
	mode, _, _ := resolveTwitterSourceTarget(rawURL, "")
	return mode
}

func normalizeTweetURL(t twitter.Tweet) string {
	if u := strings.TrimSpace(t.URL); u != "" {
		return u
	}
	if t.Author != "" && t.ID != "" {
		return "https://x.com/" + t.Author + "/status/" + t.ID
	}
	if t.ID != "" {
		return "https://x.com/i/status/" + t.ID
	}
	return ""
}

func formatTweetTitle(t twitter.Tweet) string {
	snippet := strings.TrimSpace(t.ArticleTitle)
	if snippet == "" {
		snippet = strings.Join(strings.Fields(t.Text), " ")
		snippet = truncateSummary(snippet, 72)
	}

	authorLabel := ""
	switch {
	case t.AuthorName != "" && t.Author != "":
		authorLabel = fmt.Sprintf("%s (@%s)", t.AuthorName, t.Author)
	case t.Author != "":
		authorLabel = "@" + t.Author
	case t.AuthorName != "":
		authorLabel = t.AuthorName
	}

	switch {
	case authorLabel != "" && snippet != "":
		return authorLabel + "：" + snippet
	case snippet != "":
		return snippet
	case authorLabel != "":
		return authorLabel + " 的推文"
	default:
		return "X 推文"
	}
}

func formatTweetMarkdown(t twitter.Tweet, articleTitle, articleBody, articleURL string) string {
	var b strings.Builder

	if t.Author != "" {
		profileURL := "https://x.com/" + t.Author
		if t.AuthorName != "" {
			fmt.Fprintf(&b, "**%s** ([@%s](%s))\n\n", t.AuthorName, t.Author, profileURL)
		} else {
			fmt.Fprintf(&b, "[@%s](%s)\n\n", t.Author, profileURL)
		}
	} else if t.AuthorName != "" {
		fmt.Fprintf(&b, "**%s**\n\n", t.AuthorName)
	}

	if t.IsArticle && articleBody != "" {
		heading := firstNonEmpty(articleTitle, t.ArticleTitle)
		if heading != "" {
			fmt.Fprintf(&b, "## %s\n\n", heading)
		}
		b.WriteString(strings.TrimSpace(articleBody))
		b.WriteString("\n")
	} else {
		if text := strings.TrimSpace(t.Text); text != "" {
			b.WriteString(text)
			b.WriteString("\n")
		}
	}

	if len(t.Media) > 0 {
		b.WriteString("\n")
		for _, m := range t.Media {
			m = strings.TrimSpace(m)
			if m == "" {
				continue
			}
			fmt.Fprintf(&b, "![](%s)\n\n", m)
		}
	}

	if !t.IsArticle && articleBody != "" {
		b.WriteString("\n---\n\n")
		if articleTitle != "" {
			fmt.Fprintf(&b, "### 附带文章：%s\n\n", articleTitle)
		} else {
			b.WriteString("### 附带文章全文\n\n")
		}
		if articleURL != "" {
			fmt.Fprintf(&b, "原文链接：%s\n\n", articleURL)
		}
		b.WriteString(strings.TrimSpace(articleBody))
		b.WriteString("\n")
	}

	var stats []string
	if t.ViewCount > 0 {
		stats = append(stats, fmt.Sprintf("阅读 %d", t.ViewCount))
	}
	if t.FavoriteCount > 0 {
		stats = append(stats, fmt.Sprintf("点赞 %d", t.FavoriteCount))
	}
	if t.RetweetCount > 0 {
		stats = append(stats, fmt.Sprintf("转发 %d", t.RetweetCount))
	}
	if t.ReplyCount > 0 {
		stats = append(stats, fmt.Sprintf("回复 %d", t.ReplyCount))
	}
	if t.QuoteCount > 0 {
		stats = append(stats, fmt.Sprintf("引用 %d", t.QuoteCount))
	}
	if len(stats) > 0 {
		b.WriteString("\n---\n\n")
		b.WriteString(strings.Join(stats, " · "))
	}

	return strings.TrimSpace(b.String())
}

func parseTweetTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	for _, layout := range []string{time.RubyDate, time.RFC3339, time.RFC1123Z} {
		if ts, err := time.Parse(layout, raw); err == nil {
			utc := ts.UTC()
			return &utc
		}
	}
	return nil
}
