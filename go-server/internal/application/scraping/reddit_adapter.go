package scraping

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go-server/internal/application/reddit"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

const (
	defaultRedditLimit        = 25
	defaultRedditPages        = 1
	defaultRedditFetchTimeout = 90 * time.Second
)

// RedditConfig controls a Reddit subscription source (stored in source.Config JSON).
type RedditConfig struct {
	Mode      string `json:"mode,omitempty"`      // "subreddit" (default) or "search"
	Subreddit string `json:"subreddit,omitempty"` // e.g. "golang" or "LocalLLaMA"
	Query     string `json:"query,omitempty"`     // search keyword when mode == "search"
	Sort      string `json:"sort,omitempty"`      // "relevance", "new", "top", "hot"
	Browser   string `json:"browser,omitempty"`   // optional browser routing name
	Limit     int    `json:"limit,omitempty"`     // default 25
	Pages     int    `json:"pages,omitempty"`     // default 1
	MinScore  int    `json:"min_score,omitempty"` // minimum upvotes required to store
}

// RedditProvider fetches Reddit subreddit or search posts via the connected
// browser extension and converts them into unified ScrapedItems.
type RedditProvider struct {
	scraper *Scraper
	fetchFn func(ctx context.Context, src source.Source, cfg RedditConfig) ([]reddit.Post, error)
}

func NewRedditProvider(s *Scraper) *RedditProvider {
	p := &RedditProvider{scraper: s}
	p.fetchFn = p.fetchFromBrowser
	return p
}

func (p *RedditProvider) Descriptor() ingestion.ProviderDescriptor {
	return ingestion.ProviderDescriptor{
		Type:            "reddit",
		Name:            "Reddit",
		Description:     "Subscribe to a Reddit subreddit or keyword search via your logged-in browser.",
		RequiresBrowser: true,
		DefaultCategory: "discussion",
		URLRequired:     false,
		URLPlaceholder:  "https://www.reddit.com/r/golang/ or leave blank and set Subreddit/Query",
		ConfigSchema: []ingestion.FieldSpec{
			{
				Key:     "mode",
				Label:   "Mode",
				Type:    ingestion.FieldSelect,
				Default: "subreddit",
				Options: []ingestion.FieldOption{
					{Value: "subreddit", Label: "Subreddit"},
					{Value: "search", Label: "Keyword search"},
				},
			},
			{
				Key:         "subreddit",
				Label:       "Subreddit",
				Type:        ingestion.FieldString,
				Placeholder: "golang",
				HelpText:    "Subreddit name without r/ (or pass full URL above).",
			},
			{
				Key:         "query",
				Label:       "Search query",
				Type:        ingestion.FieldString,
				Placeholder: "AI agents",
				HelpText:    "Used when Mode is Keyword search.",
			},
			{
				Key:     "sort",
				Label:   "Sort",
				Type:    ingestion.FieldSelect,
				Default: "new",
				Options: []ingestion.FieldOption{
					{Value: "new", Label: "New"},
					{Value: "hot", Label: "Hot"},
					{Value: "top", Label: "Top"},
					{Value: "relevance", Label: "Relevance"},
				},
				Advanced: true,
			},
			{
				Key:         "min_score",
				Label:       "Minimum upvotes",
				Type:        ingestion.FieldInt,
				Placeholder: "10",
				Advanced:    true,
			},
			{
				Key:         "limit",
				Label:       "Max items per run",
				Type:        ingestion.FieldInt,
				Default:     defaultRedditLimit,
				Placeholder: "25",
				Advanced:    true,
			},
			{
				Key:         "browser",
				Label:       "Browser name",
				Type:        ingestion.FieldString,
				Placeholder: "Optional target browser",
				Advanced:    true,
			},
		},
	}
}

func (p *RedditProvider) ValidateConfig(raw json.RawMessage) error {
	cfg := parseRedditConfig(string(raw))
	if cfg.Mode != "" && cfg.Mode != "subreddit" && cfg.Mode != "search" {
		return fmt.Errorf("reddit mode must be 'subreddit' or 'search'")
	}
	return nil
}

func (p *RedditProvider) Fetch(ctx context.Context, req ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	src := req.Source
	cfg := parseRedditConfig(src.Config)

	fetchCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		fetchCtx, cancel = context.WithTimeout(ctx, defaultRedditFetchTimeout)
		defer cancel()
	}

	posts, err := p.fetchFn(fetchCtx, src, cfg)
	if err != nil {
		return nil, err
	}

	category := strings.TrimSpace(src.DefaultCategory)
	if category == "" || category == "auto" {
		category = "discussion"
	}

	items := make([]item.ScrapedItem, 0, len(posts))
	reports := make([]ingestion.ItemReport, 0, len(posts))
	seen := make(map[string]struct{}, len(posts))

	for _, post := range posts {
		postURL := strings.TrimSpace(post.URL)
		if postURL == "" {
			continue
		}
		if _, dup := seen[postURL]; dup {
			continue
		}
		seen[postURL] = struct{}{}

		title := strings.TrimSpace(post.Title)
		if title == "" {
			title = postURL
		}

		if cfg.MinScore > 0 && post.Score < cfg.MinScore {
			reports = append(reports, ingestion.ItemReport{
				Title:    title,
				URL:      postURL,
				Category: category,
				Status:   "skipped",
				Reason:   fmt.Sprintf("upvotes %d < min_score %d", post.Score, cfg.MinScore),
			})
			continue
		}

		if p.scraper != nil && p.scraper.db != nil {
			if existing, err := p.scraper.db.GetScrapedItemFullByURL(postURL); err == nil && existing != nil {
				_ = p.scraper.db.PatchItemCounters(existing.ID, map[string]any{
					"score":        post.Score,
					"num_comments": post.NumComments,
				})
				reports = append(reports, ingestion.ItemReport{
					ItemID:   existing.ID,
					Title:    title,
					URL:      postURL,
					Category: category,
					Status:   "kept_existing",
					Reason:   "条目已存在，跳过重复分析",
				})
				continue
			}
		}

		var publishedAt *time.Time
		if post.CreatedUTC > 0 {
			t := time.Unix(int64(post.CreatedUTC), 0)
			publishedAt = &t
		}

		body := strings.TrimSpace(post.Body)
		if body == "" && post.ContentURL != "" && post.ContentURL != postURL {
			body = fmt.Sprintf("External link: %s", post.ContentURL)
		}
		summary := body
		if len([]rune(summary)) > 280 {
			summary = string([]rune(summary)[:280]) + "..."
		}

		metaMap := map[string]any{
			"platform":     "reddit",
			"post_id":      post.ID,
			"author":       post.Author,
			"subreddit":    post.Subreddit,
			"score":        post.Score,
			"num_comments": post.NumComments,
		}
		if post.ContentURL != "" {
			metaMap["content_url"] = post.ContentURL
		}
		metaBytes, _ := json.Marshal(metaMap)

		origin := src.Name
		if post.Subreddit != "" {
			origin = "r/" + post.Subreddit
		}

		items = append(items, item.ScrapedItem{
			SourceID:       src.ID,
			OriginSource:   origin,
			Title:          title,
			URL:            postURL,
			Summary:        summary,
			Content:        body,
			Category:       category,
			SourceCategory: src.Category,
			PublishedAt:    publishedAt,
			Metadata:       string(metaBytes),
		})
		reports = append(reports, ingestion.ItemReport{
			Title:    title,
			URL:      postURL,
			Category: category,
			Status:   "stored",
			Texts: []source.FetchTextResult{{
				Kind:   "content",
				Status: "stored",
				Source: "reddit",
				URL:    postURL,
				Chars:  len([]rune(body)),
			}},
		})
	}

	return &ingestion.FetchResult{
		Items:   items,
		Reports: reports,
	}, nil
}

func (p *RedditProvider) fetchFromBrowser(ctx context.Context, src source.Source, cfg RedditConfig) ([]reddit.Post, error) {
	if p.scraper == nil || p.scraper.wsManager == nil {
		return nil, fmt.Errorf("browser connection not available")
	}
	opts := reddit.Options{
		Browser: cfg.Browser,
		Limit:   cfg.Limit,
		Pages:   cfg.Pages,
	}
	if opts.Limit <= 0 {
		opts.Limit = defaultRedditLimit
	}
	if opts.Pages <= 0 {
		opts.Pages = defaultRedditPages
	}

	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	subreddit := strings.TrimPrefix(strings.TrimSpace(cfg.Subreddit), "r/")
	if subreddit == "" {
		subreddit = extractSubredditFromURL(src.URL)
	}

	if mode == "search" {
		query := strings.TrimSpace(cfg.Query)
		if query == "" {
			query = strings.TrimSpace(src.URL)
		}
		if query == "" {
			return nil, fmt.Errorf("reddit search requires query in config")
		}
		sortBy := strings.TrimSpace(cfg.Sort)
		if sortBy == "" {
			sortBy = "new"
		}
		return reddit.FetchSearchPages(ctx, p.scraper.wsManager, p.scraper.logger, query, subreddit, sortBy, opts)
	}

	if subreddit == "" {
		return nil, fmt.Errorf("reddit subreddit is required (set subreddit in config or URL)")
	}
	return reddit.FetchSubredditPages(ctx, p.scraper.wsManager, p.scraper.logger, subreddit, opts)
}

func parseRedditConfig(raw string) RedditConfig {
	var cfg RedditConfig
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	// Tolerate string-typed numeric fields coming from generic dynamic forms.
	var generic map[string]any
	if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &generic) == nil {
		if cfg.Limit == 0 {
			cfg.Limit = anyToInt(generic["limit"])
		}
		if cfg.Pages == 0 {
			cfg.Pages = anyToInt(generic["pages"])
		}
		if cfg.MinScore == 0 {
			cfg.MinScore = anyToInt(generic["min_score"])
		}
	}
	return cfg
}

func extractSubredditFromURL(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	idx := strings.Index(strings.ToLower(s), "/r/")
	if idx < 0 {
		return ""
	}
	rest := s[idx+3:]
	if slash := strings.IndexByte(rest, '/'); slash >= 0 {
		rest = rest[:slash]
	}
	if q := strings.IndexByte(rest, '?'); q >= 0 {
		rest = rest[:q]
	}
	return strings.TrimSpace(rest)
}

func anyToInt(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	default:
		return 0
	}
}
