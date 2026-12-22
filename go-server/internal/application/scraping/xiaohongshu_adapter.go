package scraping

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-server/internal/application/xiaohongshu"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/infrastructure/media"
	"go-server/internal/ingestion"

	"go.uber.org/zap"
)

const (
	defaultXHSLimit                = 20
	defaultXHSScrollRounds         = 4
	defaultXHSFetchTimeout         = 300 * time.Second
	defaultXHSNoteDetailTimeout    = 60 * time.Second
	defaultXHSDetailPause          = 800 * time.Millisecond
	defaultXHSMaxExistingRefreshes = 8
	defaultXHSImageDownloadWorkers = 4
)

// XiaohongshuConfig controls a Xiaohongshu subscription source (stored in source.Config JSON).
type XiaohongshuConfig struct {
	Mode             string `json:"mode,omitempty"`               // "search" (default) or "user_notes"
	Query            string `json:"query,omitempty"`              // search keyword when mode == "search"
	Browser          string `json:"browser,omitempty"`            // optional target browser name
	Limit            int    `json:"limit,omitempty"`              // default 20
	ScrollRounds     int    `json:"scroll_rounds,omitempty"`      // default 4
	MinLikes         int    `json:"min_likes,omitempty"`          // minimum likes required to store
	MaxAgeDays       int    `json:"max_age_days,omitempty"`       // skip notes older than this many days when publish time is known
	FetchFullContent *bool  `json:"fetch_full_content,omitempty"` // default true: open each new note for full body, images & comments
}

func (c XiaohongshuConfig) shouldFetchFullContent() bool {
	if c.FetchFullContent == nil {
		return true
	}
	return *c.FetchFullContent
}

// XiaohongshuProvider fetches Xiaohongshu search results or user notes via the
// connected browser extension and stores them as unified ScrapedItems.
type XiaohongshuProvider struct {
	scraper     *Scraper
	fetchFn     func(ctx context.Context, src source.Source, cfg XiaohongshuConfig) ([]xiaohongshu.Note, error)
	fetchNoteFn func(ctx context.Context, noteURL string, cfg XiaohongshuConfig) (*xiaohongshu.Note, error)
	detailPause time.Duration
}

func NewXiaohongshuProvider(s *Scraper) *XiaohongshuProvider {
	p := &XiaohongshuProvider{
		scraper:     s,
		detailPause: defaultXHSDetailPause,
	}
	p.fetchFn = p.fetchFromBrowser
	p.fetchNoteFn = p.fetchNoteFromBrowser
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
				Key:         "max_age_days",
				Label:       "Max age (days)",
				Type:        ingestion.FieldInt,
				Placeholder: "0",
				HelpText:    "Skip notes published more than this many days ago. 0 disables the filter.",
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
			{
				Key:      "fetch_full_content",
				Label:    "Fetch full note content",
				Type:     ingestion.FieldBool,
				Default:  true,
				HelpText: "Open each new note in the browser to capture full text, all images, saves, and top comments.",
				Advanced: true,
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
	mediaEnabled := p.canCacheImages()

	detailFetches, refreshes := 0, 0
	for _, n := range notes {
		rawURL := strings.TrimSpace(n.URL)
		canonicalURL := rawURL
		if strings.TrimSpace(n.ID) != "" {
			canonicalURL = "https://www.xiaohongshu.com/explore/" + strings.TrimSpace(n.ID)
		}
		if rawURL == "" {
			rawURL = canonicalURL
		}
		if canonicalURL == "" {
			continue
		}
		if _, dup := seen[canonicalURL]; dup {
			continue
		}
		seen[canonicalURL] = struct{}{}

		title := strings.TrimSpace(n.Title)
		if title == "" {
			title = strings.TrimSpace(n.Desc)
			if len([]rune(title)) > 60 {
				title = string([]rune(title)[:60]) + "..."
			}
		}
		if title == "" {
			title = canonicalURL
		}

		if p.scraper != nil && p.scraper.db != nil {
			existing, err := p.scraper.db.FindScrapedItemByURLPrefix(canonicalURL)
			if (err != nil || existing == nil) && rawURL != canonicalURL {
				existing, err = p.scraper.db.GetScrapedItemFullByURL(rawURL)
			}
			if err == nil && existing != nil {
				// Refresh stored URL when we have a newer xsec_token URL so links stay openable.
				if strings.Contains(rawURL, "xsec_token=") && rawURL != existing.URL {
					_ = p.scraper.db.UpdateScrapedItemURL(existing.ID, rawURL)
				}
				if t := notePublishedAt(n); t != nil {
					_ = p.scraper.db.PatchItemPublishedAt(existing.ID, *t)
				}
				existingDetail := strings.Contains(existing.Metadata, `"detail_fetched":true`)
				needsTime := n.PublishTime == 0 && !strings.Contains(existing.Metadata, `"publish_time"`)
				needsCounterRefresh := n.CommentCount == "" || n.CollectedCount == ""
				needsMedia := false
				if mediaEnabled {
					existingImages := xiaohongshuMetadataImages(existing.Metadata)
					existingLocal, hasLocalImages := xiaohongshuMediaMetadata(existing.Metadata)
					if !hasLocalImages {
						if len(existingImages) == 0 {
							if existingDetail {
								// Text-only note (or legacy row with no images): record the
								// check so later runs do not reopen the note forever.
								patched := withXiaohongshuLocalImages(existing.Metadata, map[string]string{})
								if err := p.scraper.db.UpdateScrapedItemContent(existing.ID, existing.Content, patched); err == nil {
									existing.Metadata = patched
									existingLocal = map[string]string{}
									hasLocalImages = true
								}
							} else {
								needsMedia = true
							}
						} else {
							// Fresh signed URLs can still be mirrored without reopening the note.
							// When they have expired, fall through to a detail refresh below.
							local := p.cacheXiaohongshuImages(fetchCtx, n.ID, rawURL, existingImages)
							if len(local) == len(uniqueXiaohongshuImages(existingImages)) {
								patched := withXiaohongshuLocalImages(existing.Metadata, local)
								if err := p.scraper.db.UpdateScrapedItemContent(existing.ID, existing.Content, patched); err == nil {
									existing.Metadata = patched
									existingLocal = local
									hasLocalImages = true
								} else {
									needsMedia = true
								}
							} else {
								needsMedia = true
							}
						}
					} else if len(existingImages) > 0 && !p.localImagesUsable(existingImages, existingLocal) {
						// Files missing from the media dir (e.g. restored DB): try the
						// stored URLs again without opening the note page.
						local := p.cacheXiaohongshuImages(fetchCtx, n.ID, rawURL, existingImages)
						if len(local) > 0 {
							merged := mergeLocalImageMaps(existingLocal, local)
							patched := withXiaohongshuLocalImages(existing.Metadata, merged)
							if err := p.scraper.db.UpdateScrapedItemContent(existing.ID, existing.Content, patched); err == nil {
								existing.Metadata = patched
								existingLocal = merged
							}
						}
					}
				}
				// Existing rows stored from a search card only (detail fetch failed or
				// timed out on an earlier run) must be re-fetched and rewritten so the
				// full note body, images, comments, and publish time eventually land.
				// Rows without mirrored images are also reopened when their stored CDN
				// URLs have expired.
				needsDetail := !existingDetail || needsTime || needsCounterRefresh || needsMedia
				detailOK := false
				if refreshes < defaultXHSMaxExistingRefreshes && needsDetail && cfg.shouldFetchFullContent() && p.fetchNoteFn != nil && fetchCtx.Err() == nil {
					if detailFetches > 0 && p.detailPause > 0 {
						select {
						case <-time.After(p.detailPause):
						case <-fetchCtx.Done():
						}
					}
					detailCtx, cancel := context.WithTimeout(fetchCtx, defaultXHSNoteDetailTimeout)
					detail, detailErr := p.fetchNoteFn(detailCtx, rawURL, cfg)
					cancel()
					refreshes++
					detailFetches++
					if detailErr != nil {
						if p.scraper != nil && p.scraper.logger != nil {
							p.scraper.logger.Warn("xiaohongshu existing note detail fetch failed",
								zap.String("url", rawURL), zap.Error(detailErr))
						}
					} else if detail != nil {
						mergeXiaohongshuNote(&n, detail)
						detailOK = true
					}
				}
				if detailOK && (!existingDetail || needsMedia) {
					// Repair legacy/partial rows: persist the enriched content & metadata
					// while preserving user state (read/starred) via UpdateScrapedItemFromScrape.
					if t := notePublishedAt(n); t != nil {
						_ = p.scraper.db.PatchItemPublishedAt(existing.ID, *t)
					}
					localImages := p.cacheXiaohongshuImages(fetchCtx, n.ID, rawURL, n.Images)
					if mediaEnabled && localImages == nil {
						localImages = map[string]string{}
					}
					finalTitle := strings.TrimSpace(n.Title)
					if finalTitle == "" {
						finalTitle = title
					}
					body := buildXiaohongshuMarkdown(n, finalTitle)
					summary := buildXiaohongshuSummary(n, finalTitle)
					meta := buildXiaohongshuMetadata(n, true, localImages)
					if err := p.scraper.db.UpdateScrapedItemFromScrape(existing.ID, finalTitle, summary, body, category, meta, notePublishedAt(n)); err != nil {
						return nil, err
					}
					title = finalTitle
				}
				if err := p.scraper.db.PatchItemCounters(existing.ID, map[string]any{
					"view_count":      n.ViewCount,
					"liked_count":     n.LikedCount,
					"collected_count": n.CollectedCount,
					"comment_count":   n.CommentCount,
					"share_count":     n.ShareCount,
				}); err != nil {
					return nil, err
				}
				reports = append(reports, ingestion.ItemReport{
					ItemID:   existing.ID,
					Title:    title,
					URL:      canonicalURL,
					Category: category,
					Status:   "kept_existing",
					Reason:   "条目已存在，跳过重复分析",
				})
				continue
			}
		}

		likes := parseChineseCount(n.LikedCount)
		if cfg.MinLikes > 0 && likes < cfg.MinLikes {
			reports = append(reports, ingestion.ItemReport{
				Title:    title,
				URL:      canonicalURL,
				Category: category,
				Status:   "skipped",
				Reason:   fmt.Sprintf("likes %d < min_likes %d", likes, cfg.MinLikes),
			})
			continue
		}

		// List cards (user_notes / search) do not include full desc, all images,
		// saves/comments, or publish time. Enrich each new note via FetchNote using
		// the tokenized URL before storing whenever any of those are missing.
		detailFetched := false
		if cfg.shouldFetchFullContent() && p.fetchNoteFn != nil && fetchCtx.Err() == nil &&
			(strings.TrimSpace(n.Desc) == "" || n.PublishTime == 0 || n.CollectedCount == "" || n.CommentCount == "") {
			if detailFetches > 0 && p.detailPause > 0 {
				select {
				case <-time.After(p.detailPause):
				case <-fetchCtx.Done():
				}
			}
			if fetchCtx.Err() == nil {
				detailCtx, detailCancel := context.WithTimeout(fetchCtx, defaultXHSNoteDetailTimeout)
				detail, err := p.fetchNoteFn(detailCtx, rawURL, cfg)
				detailCancel()
				detailFetches++
				if err != nil {
					if p.scraper != nil && p.scraper.logger != nil {
						p.scraper.logger.Warn("xiaohongshu note detail fetch failed",
							zap.String("url", rawURL), zap.Error(err))
					}
				} else if detail != nil {
					mergeXiaohongshuNote(&n, detail)
					detailFetched = true
					if t := strings.TrimSpace(n.Title); t != "" {
						title = t
					}
				}
			}
		}

		publishedAt := notePublishedAt(n)
		if cfg.MaxAgeDays > 0 && publishedAt != nil {
			cutoff := time.Now().AddDate(0, 0, -cfg.MaxAgeDays)
			if publishedAt.Before(cutoff) {
				reports = append(reports, ingestion.ItemReport{
					Title:    title,
					URL:      canonicalURL,
					Category: category,
					Status:   "skipped",
					Reason:   fmt.Sprintf("published %s is older than %d days", publishedAt.Format("2006-01-02"), cfg.MaxAgeDays),
				})
				continue
			}
		}

		var localImages map[string]string
		if mediaEnabled {
			localImages = p.cacheXiaohongshuImages(fetchCtx, n.ID, rawURL, n.Images)
			if localImages == nil {
				localImages = map[string]string{}
			}
		}

		body := buildXiaohongshuMarkdown(n, title)
		summary := buildXiaohongshuSummary(n, title)
		meta := buildXiaohongshuMetadata(n, detailFetched, localImages)

		origin := src.Name
		if strings.TrimSpace(n.Author) != "" {
			origin = "小红书 · " + strings.TrimSpace(n.Author)
		}

		storeURL := rawURL
		if storeURL == "" {
			storeURL = canonicalURL
		}
		items = append(items, item.ScrapedItem{
			SourceID:       src.ID,
			OriginSource:   origin,
			Title:          title,
			URL:            storeURL,
			Summary:        summary,
			Content:        body,
			Category:       category,
			SourceCategory: src.Category,
			PublishedAt:    publishedAt,
			Metadata:       meta,
		})
		reports = append(reports, ingestion.ItemReport{
			Title:    title,
			URL:      storeURL,
			Category: category,
			Status:   "stored",
			Texts: []source.FetchTextResult{{
				Kind:   "content",
				Status: "stored",
				Source: "xiaohongshu",
				URL:    storeURL,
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

func (p *XiaohongshuProvider) fetchNoteFromBrowser(ctx context.Context, noteURL string, cfg XiaohongshuConfig) (*xiaohongshu.Note, error) {
	if p.scraper == nil || p.scraper.wsManager == nil {
		return nil, fmt.Errorf("browser connection not available")
	}
	return xiaohongshu.FetchNote(ctx, p.scraper.wsManager, p.scraper.logger, noteURL, xiaohongshu.Options{
		Browser: cfg.Browser,
	})
}

func mergeXiaohongshuNote(dst *xiaohongshu.Note, detail *xiaohongshu.Note) {
	if detail == nil {
		return
	}
	if s := strings.TrimSpace(detail.Title); s != "" {
		dst.Title = s
	}
	if s := strings.TrimSpace(detail.Desc); s != "" {
		dst.Desc = s
	}
	if s := strings.TrimSpace(detail.Type); s != "" {
		dst.Type = s
	}
	if s := strings.TrimSpace(detail.Author); s != "" {
		dst.Author = s
	}
	if s := strings.TrimSpace(detail.AuthorID); s != "" {
		dst.AuthorID = s
	}
	if detail.ViewCount != "" {
		dst.ViewCount = detail.ViewCount
	}
	if s := strings.TrimSpace(detail.LikedCount); s != "" {
		dst.LikedCount = s
	}
	if s := strings.TrimSpace(detail.CollectedCount); s != "" {
		dst.CollectedCount = s
	}
	if s := strings.TrimSpace(detail.CommentCount); s != "" {
		dst.CommentCount = s
	}
	if s := strings.TrimSpace(detail.ShareCount); s != "" {
		dst.ShareCount = s
	}
	if detail.PublishTime > 0 {
		dst.PublishTime = detail.PublishTime
	}
	if len(detail.Images) > 0 {
		dst.Images = detail.Images
	}
	if len(detail.Comments) > 0 {
		dst.Comments = detail.Comments
	}
}

func buildXiaohongshuSummary(n xiaohongshu.Note, title string) string {
	summary := strings.TrimSpace(n.Desc)
	if summary == "" {
		summary = title
	}
	if len([]rune(summary)) > 220 {
		summary = string([]rune(summary)[:220]) + "..."
	}
	return summary
}

func (p *XiaohongshuProvider) mediaStore() *media.Store {
	if p == nil || p.scraper == nil {
		return nil
	}
	return p.scraper.MediaStore()
}

func (p *XiaohongshuProvider) canCacheImages() bool {
	store := p.mediaStore()
	return store != nil && store.Enabled()
}

// cacheXiaohongshuImages mirrors a note's images into the local media store
// and returns a map from the original CDN URL to the local /api/media path.
// It returns nil when media mirroring is disabled; an empty non-nil map means
// mirroring ran but the note had no images (or every download failed).
func (p *XiaohongshuProvider) cacheXiaohongshuImages(ctx context.Context, noteID, noteURL string, images []string) map[string]string {
	store := p.mediaStore()
	if store == nil || !store.Enabled() {
		return nil
	}
	local := make(map[string]string)
	unique := uniqueXiaohongshuImages(images)
	if len(unique) == 0 || ctx.Err() != nil {
		return local
	}

	id := safeMediaSegment(noteID)
	if id == "" {
		if raw := strings.TrimSpace(noteURL); raw != "" {
			sum := sha1.Sum([]byte(raw))
			id = hex.EncodeToString(sum[:8])
		} else {
			id = "note"
		}
	}
	referer := strings.TrimSpace(noteURL)
	if referer == "" {
		referer = "https://www.xiaohongshu.com/"
	}

	type imageTask struct {
		index int
		url   string
	}
	tasks := make([]imageTask, 0, len(unique))
	seen := make(map[string]struct{}, len(unique))
	for _, raw := range images {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		tasks = append(tasks, imageTask{index: len(tasks), url: raw})
	}
	if len(tasks) == 0 {
		return local
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, defaultXHSImageDownloadWorkers)
	for _, task := range tasks {
		task := task
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			rel := fmt.Sprintf("xiaohongshu/%s/%d", id, task.index)
			err := store.Fetch(ctx, rel, task.url, map[string]string{"Referer": referer})
			if err != nil {
				if p.scraper != nil && p.scraper.logger != nil {
					p.scraper.logger.Debug("xiaohongshu image mirror failed",
						zap.String("note_id", noteID),
						zap.String("url", task.url),
						zap.Error(err))
				}
				return
			}
			mu.Lock()
			local[task.url] = media.URLPath(rel)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return local
}

func uniqueXiaohongshuImages(images []string) []string {
	seen := make(map[string]struct{}, len(images))
	out := make([]string, 0, len(images))
	for _, raw := range images {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		out = append(out, raw)
	}
	return out
}

func safeMediaSegment(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" || out == "." || out == ".." {
		return ""
	}
	return out
}

// xiaohongshuMediaMetadata returns the stored original->local image map and
// whether the metadata carries the local_images field at all.
func xiaohongshuMediaMetadata(metadata string) (map[string]string, bool) {
	if strings.TrimSpace(metadata) == "" {
		return nil, false
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(metadata), &raw); err != nil {
		return nil, false
	}
	value, ok := raw["local_images"]
	if !ok {
		return nil, false
	}
	out := make(map[string]string)
	if m, ok := value.(map[string]any); ok {
		for k, v := range m {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out[k] = s
			}
		}
	}
	return out, true
}

func xiaohongshuMetadataImages(metadata string) []string {
	if strings.TrimSpace(metadata) == "" {
		return nil
	}
	var raw struct {
		Images []string `json:"images"`
	}
	if err := json.Unmarshal([]byte(metadata), &raw); err != nil {
		return nil
	}
	return uniqueXiaohongshuImages(raw.Images)
}

func withXiaohongshuLocalImages(metadata string, local map[string]string) string {
	var raw map[string]any
	if err := json.Unmarshal([]byte(metadata), &raw); err != nil || raw == nil {
		raw = map[string]any{}
	}
	if local == nil {
		local = map[string]string{}
	}
	raw["local_images"] = local
	encoded, err := json.Marshal(raw)
	if err != nil {
		return metadata
	}
	return string(encoded)
}

func mergeLocalImageMaps(base, extra map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		merged[k] = v
	}
	for k, v := range extra {
		merged[k] = v
	}
	return merged
}

func (p *XiaohongshuProvider) localImagesUsable(images []string, local map[string]string) bool {
	store := p.mediaStore()
	if store == nil || !store.Enabled() {
		return true
	}
	for _, raw := range uniqueXiaohongshuImages(images) {
		path, ok := local[raw]
		if !ok || strings.TrimSpace(path) == "" {
			return false
		}
		rel := strings.TrimPrefix(path, media.MediaRoutePrefix)
		if rel == path {
			rel = strings.TrimPrefix(path, "/")
		}
		if !store.Exists(rel) {
			return false
		}
	}
	return true
}

func buildXiaohongshuMetadata(n xiaohongshu.Note, detailFetched bool, localImages map[string]string) string {
	metaMap := map[string]any{
		"platform":        "xiaohongshu",
		"note_id":         n.ID,
		"author":          n.Author,
		"author_id":       n.AuthorID,
		"note_type":       n.Type,
		"view_count":      n.ViewCount,
		"liked_count":     n.LikedCount,
		"collected_count": n.CollectedCount,
		"comment_count":   n.CommentCount,
		"share_count":     n.ShareCount,
		"detail_fetched":  detailFetched,
	}
	if len(n.Images) > 0 {
		metaMap["images"] = n.Images
	}
	if localImages != nil {
		metaMap["local_images"] = localImages
	}
	if len(n.Comments) > 0 {
		metaMap["comments_captured"] = len(n.Comments)
	}
	if n.PublishTime > 0 {
		metaMap["publish_time"] = n.PublishTime
	}
	metaBytes, _ := json.Marshal(metaMap)
	return string(metaBytes)
}

func buildXiaohongshuMarkdown(n xiaohongshu.Note, title string) string {
	var sb strings.Builder
	body := strings.TrimSpace(n.Desc)
	if body == "" {
		body = title
	}
	sb.WriteString(body)
	if len(n.Images) > 0 {
		sb.WriteString("\n\n")
		for _, img := range n.Images {
			if u := strings.TrimSpace(img); u != "" {
				sb.WriteString(fmt.Sprintf("![](%s)\n", u))
			}
		}
	}
	if len(n.Comments) > 0 {
		sb.WriteString("\n### 热门评论\n\n")
		limit := min(len(n.Comments), 10)
		for _, c := range n.Comments[:limit] {
			text := strings.TrimSpace(c.Content)
			if text == "" {
				continue
			}
			author := strings.TrimSpace(c.Author)
			if author == "" {
				author = "用户"
			}
			if likes := strings.TrimSpace(c.LikeCount); likes != "" && likes != "0" {
				sb.WriteString(fmt.Sprintf("- **%s**（%s 赞）：%s\n", author, likes, text))
			} else {
				sb.WriteString(fmt.Sprintf("- **%s**：%s\n", author, text))
			}
			for j, sub := range c.SubComments {
				if j >= 2 {
					break
				}
				subText := strings.TrimSpace(sub.Content)
				if subText == "" {
					continue
				}
				subAuthor := strings.TrimSpace(sub.Author)
				if subAuthor == "" {
					subAuthor = "回复"
				}
				sb.WriteString(fmt.Sprintf("  - **%s**：%s\n", subAuthor, subText))
			}
		}
	}
	return sb.String()
}

func notePublishedAt(n xiaohongshu.Note) *time.Time {
	if n.PublishTime <= 0 {
		return nil
	}
	t := time.UnixMilli(n.PublishTime).UTC()
	return &t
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
		if cfg.MaxAgeDays == 0 {
			cfg.MaxAgeDays = anyToInt(generic["max_age_days"])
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
