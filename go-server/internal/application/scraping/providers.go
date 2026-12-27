package scraping

import (
	"context"
	"encoding/json"

	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

// legacyRunProvider adapts Scraper's built-in stateful runners (RSS, API,
// WebScrape) to the unified ingestion.Provider contract while keeping their
// full incremental backfill and async browser-queue behavior intact.
type legacyRunProvider struct {
	desc    ingestion.ProviderDescriptor
	scraper *Scraper
	runFn   func(ctx context.Context, src *source.Source, run *scrapeRun) (int, error)
}

func (p *legacyRunProvider) Descriptor() ingestion.ProviderDescriptor { return p.desc }

func (p *legacyRunProvider) ValidateConfig(_ json.RawMessage) error { return nil }

func (p *legacyRunProvider) Fetch(_ context.Context, _ ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	return &ingestion.FetchResult{HandledPersistence: true}, nil
}

// adapterBridgeProvider adapts an existing SourceAdapter (YouTube, Podcast,
// Twitter) to the unified ingestion.Provider interface.
type adapterBridgeProvider struct {
	desc    ingestion.ProviderDescriptor
	adapter SourceAdapter
}

func (p *adapterBridgeProvider) Descriptor() ingestion.ProviderDescriptor { return p.desc }

func (p *adapterBridgeProvider) ValidateConfig(_ json.RawMessage) error { return nil }

func (p *adapterBridgeProvider) Fetch(ctx context.Context, req ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	var reports []ItemReport
	var items, err = func() ([]ItemReport, error) { return nil, nil }()
	_ = items
	_ = err

	if streaming, ok := p.adapter.(streamingAdapter); ok {
		if sink := runItemSinkFromContext(ctx); sink != nil {
			added, note, fetchErr := streaming.FetchStreaming(ctx, req.Source, sink)
			if fetchErr != nil {
				return nil, fetchErr
			}
			return &ingestion.FetchResult{
				HandledPersistence: true,
				AddedCount:         added,
				SummaryNote:        note,
			}, nil
		}
	}
	if noted, ok := p.adapter.(reportingAdapterWithNote); ok {
		fetched, reps, note, fetchErr := noted.FetchWithReportsAndNote(ctx, req.Source)
		if fetchErr != nil {
			return nil, fetchErr
		}
		reports = reps
		return &ingestion.FetchResult{
			Items:       fetched,
			Reports:     toIngestionReports(reports),
			SummaryNote: note,
		}, nil
	}
	if reporting, ok := p.adapter.(reportingAdapter); ok {
		fetched, reps, fetchErr := reporting.FetchWithReports(ctx, req.Source)
		if fetchErr != nil {
			return nil, fetchErr
		}
		reports = reps
		return &ingestion.FetchResult{
			Items:   fetched,
			Reports: toIngestionReports(reports),
		}, nil
	}
	fetched, fetchErr := p.adapter.Fetch(ctx, req.Source)
	if fetchErr != nil {
		return nil, fetchErr
	}
	return &ingestion.FetchResult{Items: fetched}, nil
}

func toIngestionReports(in []ItemReport) []ingestion.ItemReport {
	if len(in) == 0 {
		return nil
	}
	out := make([]ingestion.ItemReport, len(in))
	for i, r := range in {
		out[i] = ingestion.ItemReport{
			ItemID:     r.ItemID,
			Title:      r.Title,
			URL:        r.URL,
			Category:   r.Category,
			Status:     r.Status,
			Reason:     r.Reason,
			ErrorStage: r.ErrorStage,
			Texts:      r.Texts,
		}
	}
	return out
}

func fromIngestionReports(in []ingestion.ItemReport) []ItemReport {
	if len(in) == 0 {
		return nil
	}
	out := make([]ItemReport, len(in))
	for i, r := range in {
		out[i] = ItemReport{
			ItemID:     r.ItemID,
			Title:      r.Title,
			URL:        r.URL,
			Category:   r.Category,
			Status:     r.Status,
			Reason:     r.Reason,
			ErrorStage: r.ErrorStage,
			Texts:      r.Texts,
		}
	}
	return out
}

func registerBuiltinProviders(s *Scraper, reg *ingestion.Registry) {
	_ = reg.RegisterProvider(&legacyRunProvider{
		desc: ingestion.ProviderDescriptor{
			Type:            "rss",
			Name:            "RSS / Atom",
			Description:     "Subscribe to any RSS or Atom feed with optional full-article extraction.",
			RequiresBrowser: false,
			DefaultCategory: "auto",
			URLRequired:     true,
			URLPlaceholder:  "https://example.com/feed.xml",
			ConfigSchema: []ingestion.FieldSpec{
				{Key: "full_content", Label: "Fetch full article body", Type: ingestion.FieldBool, Default: false},
				{Key: "max_items", Label: "Max items per run", Type: ingestion.FieldInt, Placeholder: "30", Advanced: true},
				{Key: "max_backfill", Label: "Max backfill per run", Type: ingestion.FieldInt, Placeholder: "10", Advanced: true},
			},
		},
		scraper: s,
		runFn: func(ctx context.Context, src *source.Source, run *scrapeRun) (int, error) {
			return s.scrapeRSSWithContext(ctx, src, run)
		},
	})

	_ = reg.RegisterProvider(&legacyRunProvider{
		desc: ingestion.ProviderDescriptor{
			Type:            "web_scrape",
			Name:            "Web / Blog list",
			Description:     "Scrape a web page or crawl article links from a blog index page.",
			RequiresBrowser: true,
			DefaultCategory: "blog",
			URLRequired:     true,
			URLPlaceholder:  "https://example.com/blog",
			ConfigSchema: []ingestion.FieldSpec{
				{Key: "crawl_links", Label: "Crawl article links on page", Type: ingestion.FieldBool, Default: true},
				{Key: "list_selector", Label: "List container selector", Type: ingestion.FieldString, Placeholder: "main, article", Advanced: true},
				{Key: "article_link_selector", Label: "Article link selector", Type: ingestion.FieldString, Placeholder: "a[href*='/posts/']", Advanced: true},
				{Key: "article_url_pattern", Label: "Article URL regex", Type: ingestion.FieldString, Placeholder: "/202[0-9]/", Advanced: true},
				{Key: "max_items", Label: "Max items per run", Type: ingestion.FieldInt, Placeholder: "20", Advanced: true},
			},
		},
		scraper: s,
		runFn: func(ctx context.Context, src *source.Source, run *scrapeRun) (int, error) {
			return s.ScrapeWebWithRun(ctx, src, run)
		},
	})

	_ = reg.RegisterProvider(&legacyRunProvider{
		desc: ingestion.ProviderDescriptor{
			Type:            "api",
			Name:            "JSON API",
			Description:     "Poll a structured JSON HTTP API endpoint.",
			RequiresBrowser: false,
			DefaultCategory: "news",
			URLRequired:     true,
			URLPlaceholder:  "https://api.example.com/items",
			ConfigSchema: []ingestion.FieldSpec{
				{Key: "max_items", Label: "Max items per run", Type: ingestion.FieldInt, Placeholder: "30", Advanced: true},
			},
		},
		scraper: s,
		runFn: func(ctx context.Context, src *source.Source, run *scrapeRun) (int, error) {
			return s.ScrapeAPIWithRun(ctx, *src, run)
		},
	})

	_ = reg.RegisterProvider(&adapterBridgeProvider{
		desc: ingestion.ProviderDescriptor{
			Type:            "youtube",
			Name:            "YouTube",
			Description:     "Subscribe to a YouTube channel or playlist with captions and ASR fallback.",
			RequiresBrowser: false,
			DefaultCategory: "video",
			URLRequired:     true,
			URLPlaceholder:  "https://www.youtube.com/@channel or channel RSS URL",
			ConfigSchema: []ingestion.FieldSpec{
				{Key: "max_items", Label: "Max videos per run", Type: ingestion.FieldInt, Placeholder: "10", Advanced: true},
			},
		},
		adapter: s.youtube,
	})

	_ = reg.RegisterProvider(&adapterBridgeProvider{
		desc: ingestion.ProviderDescriptor{
			Type:            "podcast",
			Name:            "Podcast",
			Description:     "Subscribe to a podcast RSS feed with show notes and transcripts.",
			RequiresBrowser: false,
			DefaultCategory: "podcast",
			URLRequired:     true,
			URLPlaceholder:  "https://feeds.example.com/podcast.xml",
			ConfigSchema: []ingestion.FieldSpec{
				{Key: "transcribe_audio", Label: "Transcribe audio via ASR", Type: ingestion.FieldBool, Default: false, Advanced: true},
				{Key: "max_items", Label: "Max episodes per run", Type: ingestion.FieldInt, Placeholder: "10", Advanced: true},
			},
		},
		adapter: s.podcast,
	})

	_ = reg.RegisterProvider(&adapterBridgeProvider{
		desc: ingestion.ProviderDescriptor{
			Type:            "twitter",
			Name:            "X (Twitter)",
			Description:     "Subscribe to your X timeline, likes, keyword search, or a user profile. Prefers the free FxEmbed API when configured and falls back to your logged-in browser.",
			RequiresBrowser: true,
			DefaultCategory: "tweet",
			URLRequired:     false,
			URLPlaceholder:  "https://x.com/home (timeline), /search, /likes, x.com/<user>, or a status URL",
			ConfigSchema: []ingestion.FieldSpec{
				{
					Key:     "kind",
					Label:   "Timeline",
					Type:    ingestion.FieldSelect,
					Default: "for_you",
					Options: []ingestion.FieldOption{
						{Value: "for_you", Label: "For You"},
						{Value: "following", Label: "Following"},
					},
				},
				{Key: "min_likes", Label: "Minimum likes", Type: ingestion.FieldInt, Placeholder: "50", Advanced: true},
				{Key: "min_views", Label: "Minimum views", Type: ingestion.FieldInt, Placeholder: "1000", Advanced: true},
				{Key: "max_items", Label: "Max tweets per run", Type: ingestion.FieldInt, Default: 40, Placeholder: "40", Advanced: true},
				{Key: "browser", Label: "Browser name", Type: ingestion.FieldString, Placeholder: "Optional target browser", Advanced: true},
			},
		},
		adapter: s.twitter,
	})

	_ = reg.RegisterProvider(NewRedditProvider(s))
	_ = reg.RegisterProvider(NewXiaohongshuProvider(s))
	_ = reg.RegisterProvider(NewGitHubTrendingProvider(s))
	_ = reg.RegisterProvider(NewGitHubReleasesProvider(s))
}
