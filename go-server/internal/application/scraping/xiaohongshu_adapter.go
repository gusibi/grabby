package scraping

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go-server/internal/application/xiaohongshu"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

const (
	defaultXHSLimit        = 20
	defaultXHSScrollRounds = 4
	defaultXHSFetchTimeout = 120 * time.Second
)

// XiaohongshuConfig controls a Xiaohongshu subscription source (stored in source.Config JSON).
type XiaohongshuConfig struct {
	Mode         string `json:"mode,omitempty"`          // "search" (default) or "user_notes"
	Query        string `json:"query,omitempty"`         // search keyword when mode == "search"
	Browser      string `json:"browser,omitempty"`       // optional target browser name
	Limit        int    `json:"limit,omitempty"`         // default 20
	ScrollRounds int    `json:"scroll_rounds,omitempty"` // default 4
	MinLikes     int    `json:"min_likes,omitempty"`     // minimum likes required to store
}

// XiaohongshuProvider fetches Xiaohongshu search results or user notes via the
// connected browser extension and stores them as unified ScrapedItems.
type XiaohongshuProvider struct {
	scraper *Scraper
	fetchFn func(ctx context.Context, src source.Source, cfg XiaohongshuConfig) ([]xiaohongshu.Note, error)
}

func NewXiaohongshuProvider(s *Scraper) *XiaohongshuProvider {
	p := &XiaohongshuProvider{scraper: s}
	p.fetchFn = p.fetchFromBrowser
	return p
}

func (p *XiaohongshuProvider) Descriptor() ingestion.ProviderDescriptor {
	return ingestion.ProviderDescriptor{
		Type:            "xiaohongshu",
		Name:            "Xiaohongshu (小红书)",
		Description:     "Subscribe to Xiaohongshu keyword searches or creator profile notes via your logged-in browser.",
		RequiresBrowser: true,
		DefaultCategory: "social",
		URLRequired:     false,
		URLPlaceholder:  "https://www.xiaohongshu.com/user/profile/... (for user_notes)",
		ConfigSchema: []ingestion.FieldSpec{
			{
				Key:     "mode",
				Label:   "Mode",
				Type:    ingestion.FieldSelect,
				Default: "search",
				Options: []ingestion.FieldOption{
					{Value: "search", Label: "Keyword search"},
					{Value: "user_notes", Label: "Creator notes"},
				},
			},
			{
				Key:         "query",
				Label:       "Search keyword",
				Type:        ingestion.FieldString,
				Placeholder: "AI 产品设计",
				HelpText:    "Used when Mode is Keyword search.",
			},
			{
				Key:         "min_likes",
				Label:       "Minimum likes",
				Type:        ingestion.FieldInt,
				Placeholder: "50",
				Advanced:    true,
			},
			{
				Key:         "limit",
				Label:       "Max notes per run",
				Type:        ingestion.FieldInt,
				Default:     defaultXHSLimit,
				Placeholder: "20",
				Advanced:    true,
			},
			{
				Key:         "scroll_rounds",
				Label:       "Scroll rounds",
				Type:        ingestion.FieldInt,
				Default:     defaultXHSScrollRounds,
				Placeholder: "4",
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

func (p *XiaohongshuProvider) ValidateConfig(raw json.RawMessage) error {
	cfg := parseXiaohongshuConfig(string(raw))
	if cfg.Mode != "" && cfg.Mode != "search" && cfg.Mode != "user_notes" {
		return fmt.Errorf("xiaohongshu mode must be 'search' or 'user_notes'")
	}
	return nil
}

func (p *XiaohongshuProvider) Fetch(ctx context.Context, req ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	src := req.Source
	cfg := parseXiaohongshuConfig(src.Config)

	fetchCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		fetchCtx, cancel = context.WithTimeout(ctx, defaultXHSFetchTimeout)
		defer cancel()
	}

	notes, err := p.fetchFn(fetchCtx, src, cfg)
	if err != nil {
		return nil, err
	}

	category := strings.TrimSpace(src.DefaultCategory)
	if category == "" || category == "auto" {
		category = "social"
	}

	items := make([]item.ScrapedItem, 0, len(notes))
	reports := make([]ingestion.ItemReport, 0, len(notes))
	seen := make(map[string]struct{}, len(notes))

	for _, n := range notes {
		noteURL := strings.TrimSpace(n.URL)
		if noteURL == "" && n.ID != "" {
			noteURL = "https://www.xiaohongshu.com/explore/" + n.ID
		}
		if noteURL == "" {
			continue
		}
		if _, dup := seen[noteURL]; dup {
			continue
		}
		seen[noteURL] = struct{}{}

		title := strings.TrimSpace(n.Title)
		if title == "" {
			title = strings.TrimSpace(n.Desc)
			if len([]rune(title)) > 60 {
				title = string([]rune(title)[:60]) + "..."
			}
		}
		if title == "" {
			title = noteURL
		}

		likes := parseChineseCount(n.LikedCount)
		if cfg.MinLikes > 0 && likes < cfg.MinLikes {
			reports = append(reports, ingestion.ItemReport{
				Title:    title,
				URL:      noteURL,
				Category: category,
				Status:   "skipped",
				Reason:   fmt.Sprintf("likes %d < min_likes %d", likes, cfg.MinLikes),
			})
			continue
		}

		if p.scraper != nil && p.scraper.db != nil {
			if existing, err := p.scraper.db.GetScrapedItemFullByURL(noteURL); err == nil && existing != nil {
				reports = append(reports, ingestion.ItemReport{
					ItemID:   existing.ID,
					Title:    title,
					URL:      noteURL,
					Category: category,
					Status:   "kept_existing",
					Reason:   "条目已存在，跳过重复分析",
				})
				continue
			}
		}

		body := strings.TrimSpace(n.Desc)
		if body == "" {
			body = title
		}
		if len(n.Images) > 0 {
			var sb strings.Builder
			sb.WriteString(body)
			sb.WriteString("\n\n")
			for _, img := range n.Images {
				if strings.TrimSpace(img) != "" {
					sb.WriteString(fmt.Sprintf("![](%s)\n", strings.TrimSpace(img)))
				}
			}
			body = sb.String()
		}
		summary := strings.TrimSpace(n.Desc)
		if summary == "" {
			summary = title
		}
		if len([]rune(summary)) > 220 {
			summary = string([]rune(summary)[:220]) + "..."
		}

		metaMap := map[string]any{
			"platform":        "xiaohongshu",
			"note_id":         n.ID,
			"author":          n.Author,
			"author_id":       n.AuthorID,
			"note_type":       n.Type,
			"liked_count":     n.LikedCount,
			"collected_count": n.CollectedCount,
			"comment_count":   n.CommentCount,
		}
		if len(n.Images) > 0 {
			metaMap["images"] = n.Images
		}
		metaBytes, _ := json.Marshal(metaMap)

		origin := src.Name
		if strings.TrimSpace(n.Author) != "" {
			origin = "小红书 · " + strings.TrimSpace(n.Author)
		}

		now := time.Now()
		items = append(items, item.ScrapedItem{
			SourceID:       src.ID,
			OriginSource:   origin,
			Title:          title,
			URL:            noteURL,
			Summary:        summary,
			Content:        body,
			Category:       category,
			SourceCategory: src.Category,
			PublishedAt:    &now,
			Metadata:       string(metaBytes),
		})
		reports = append(reports, ingestion.ItemReport{
			Title:    title,
			URL:      noteURL,
			Category: category,
			Status:   "stored",
			Texts: []source.FetchTextResult{{
				Kind:   "content",
				Status: "stored",
				Source: "xiaohongshu",
				URL:    noteURL,
				Chars:  len([]rune(body)),
			}},
		})
	}

	return &ingestion.FetchResult{
		Items:   items,
		Reports: reports,
	}, nil
}

func (p *XiaohongshuProvider) fetchFromBrowser(ctx context.Context, src source.Source, cfg XiaohongshuConfig) ([]xiaohongshu.Note, error) {
	if p.scraper == nil || p.scraper.wsManager == nil {
		return nil, fmt.Errorf("browser connection not available")
	}
	opts := xiaohongshu.Options{
		Browser:      cfg.Browser,
		Limit:        cfg.Limit,
		ScrollRounds: cfg.ScrollRounds,
	}
	if opts.Limit <= 0 {
		opts.Limit = defaultXHSLimit
	}
	if opts.ScrollRounds <= 0 {
		opts.ScrollRounds = defaultXHSScrollRounds
	}

	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "user_notes" {
		userURL := strings.TrimSpace(src.URL)
		if userURL == "" {
			return nil, fmt.Errorf("xiaohongshu user_notes requires profile URL")
		}
		return xiaohongshu.UserNotes(ctx, p.scraper.wsManager, p.scraper.logger, userURL, opts)
	}

	query := strings.TrimSpace(cfg.Query)
	if query == "" {
		query = strings.TrimSpace(src.URL)
	}
	if query == "" {
		return nil, fmt.Errorf("xiaohongshu search requires query in config")
	}
	return xiaohongshu.Search(ctx, p.scraper.wsManager, p.scraper.logger, query, opts)
}

func parseXiaohongshuConfig(raw string) XiaohongshuConfig {
	var cfg XiaohongshuConfig
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	var generic map[string]any
	if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &generic) == nil {
		if cfg.Limit == 0 {
			cfg.Limit = anyToInt(generic["limit"])
		}
		if cfg.ScrollRounds == 0 {
			cfg.ScrollRounds = anyToInt(generic["scroll_rounds"])
		}
		if cfg.MinLikes == 0 {
			cfg.MinLikes = anyToInt(generic["min_likes"])
		}
	}
	return cfg
}

// parseChineseCount parses strings like "128", "1.2万", "3.5k", "10+".
func parseChineseCount(raw string) int {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.TrimSuffix(s, "+")
	if s == "" {
		return 0
	}
	if strings.HasSuffix(s, "万") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(s, "万"), 64)
		if err == nil {
			return int(f * 10000)
		}
	}
	if strings.HasSuffix(s, "w") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(s, "w"), 64)
		if err == nil {
			return int(f * 10000)
		}
	}
	if strings.HasSuffix(s, "k") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(s, "k"), 64)
		if err == nil {
			return int(f * 1000)
		}
	}
	n, _ := strconv.Atoi(s)
	return n
}
