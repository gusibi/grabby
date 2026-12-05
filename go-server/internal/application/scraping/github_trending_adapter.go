package scraping

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

const (
	defaultGitHubTrendingBaseURL = "https://github.com"
	defaultGitHubTrendingMax     = 25
	defaultGitHubHTTPTimeout     = 30 * time.Second
)

// GitHubTrendingConfig controls a GitHub Trending subscription source.
type GitHubTrendingConfig struct {
	Language       string `json:"language,omitempty"`        // e.g. "go", "typescript", "python", or "" for all
	Since          string `json:"since,omitempty"`           // "daily" (default), "weekly", "monthly"
	SpokenLanguage string `json:"spoken_language,omitempty"` // e.g. "en", "zh"
	MinStarsToday  int    `json:"min_stars_today,omitempty"` // minimum period stars required
	MaxItems       int    `json:"max_items,omitempty"`       // default 25
}

// GitHubTrendingProvider scrapes GitHub Trending repositories and converts each
// repository into a unified ScrapedItem.
type GitHubTrendingProvider struct {
	scraper    *Scraper
	baseURL    string
	httpClient *http.Client
}

func NewGitHubTrendingProvider(s *Scraper) *GitHubTrendingProvider {
	return &GitHubTrendingProvider{
		scraper:    s,
		baseURL:    defaultGitHubTrendingBaseURL,
		httpClient: &http.Client{Timeout: defaultGitHubHTTPTimeout},
	}
}

func (p *GitHubTrendingProvider) Descriptor() ingestion.ProviderDescriptor {
	return ingestion.ProviderDescriptor{
		Type:            "github_trending",
		Name:            "GitHub Trending",
		Description:     "Monitor daily, weekly, or monthly trending repositories on GitHub by language.",
		RequiresBrowser: false,
		DefaultCategory: "opensource",
		URLRequired:     false,
		URLPlaceholder:  "https://github.com/trending (optional)",
		ConfigSchema: []ingestion.FieldSpec{
			{
				Key:         "language",
				Label:       "Language",
				Type:        ingestion.FieldString,
				Placeholder: "Leave blank for all, or go / python / typescript / rust",
			},
			{
				Key:     "since",
				Label:   "Time range",
				Type:    ingestion.FieldSelect,
				Default: "daily",
				Options: []ingestion.FieldOption{
					{Value: "daily", Label: "Today"},
					{Value: "weekly", Label: "This week"},
					{Value: "monthly", Label: "This month"},
				},
			},
			{
				Key:         "spoken_language",
				Label:       "Spoken language",
				Type:        ingestion.FieldString,
				Placeholder: "Optional: en, zh",
				Advanced:    true,
			},
			{
				Key:         "min_stars_today",
				Label:       "Min stars in period",
				Type:        ingestion.FieldInt,
				Placeholder: "100",
				Advanced:    true,
			},
			{
				Key:         "max_items",
				Label:       "Max repos per run",
				Type:        ingestion.FieldInt,
				Default:     defaultGitHubTrendingMax,
				Placeholder: "25",
				Advanced:    true,
			},
		},
	}
}

func (p *GitHubTrendingProvider) ValidateConfig(raw json.RawMessage) error {
	cfg := parseGitHubTrendingConfig(string(raw))
	if cfg.Since != "" && cfg.Since != "daily" && cfg.Since != "weekly" && cfg.Since != "monthly" {
		return fmt.Errorf("github_trending since must be 'daily', 'weekly', or 'monthly'")
	}
	return nil
}

func (p *GitHubTrendingProvider) Fetch(ctx context.Context, req ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	src := req.Source
	cfg := parseGitHubTrendingConfig(src.Config)

	since := strings.ToLower(strings.TrimSpace(cfg.Since))
	if since == "" {
		since = "daily"
	}
	maxItems := cfg.MaxItems
	if maxItems <= 0 {
		maxItems = defaultGitHubTrendingMax
	}

	targetURL := p.buildTrendingURL(cfg.Language, since, cfg.SpokenLanguage)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("User-Agent", "Grabby/1.0 (+https://github.com/gusibi/grabby)")
	httpReq.Header.Set("Accept", "text/html,application/xhtml+xml")

	client := p.httpClient
	if client == nil {
		client = &http.Client{Timeout: defaultGitHubHTTPTimeout}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("fetch github trending: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github trending HTTP %d", resp.StatusCode)
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("parse github trending HTML: %w", err)
	}

	category := strings.TrimSpace(src.DefaultCategory)
	if category == "" || category == "auto" {
		category = "opensource"
	}

	items := make([]item.ScrapedItem, 0, maxItems)
	reports := make([]ingestion.ItemReport, 0, maxItems)
	base := strings.TrimRight(p.baseURL, "/")
	if base == "" {
		base = defaultGitHubTrendingBaseURL
	}

	doc.Find("article.Box-row").Each(func(_ int, sel *goquery.Selection) {
		if len(items) >= maxItems {
			return
		}
		href, ok := sel.Find("h2 a").First().Attr("href")
		if !ok {
			return
		}
		repoPath := strings.Trim(strings.TrimSpace(href), "/")
		if repoPath == "" {
			return
		}
		repoURL := base + "/" + repoPath
		desc := strings.TrimSpace(sel.Find("p").First().Text())
		lang := strings.TrimSpace(sel.Find("span[itemprop='programmingLanguage']").First().Text())

		totalStars := 0
		sel.Find("a.Link--muted").Each(func(_ int, a *goquery.Selection) {
			linkHref, _ := a.Attr("href")
			if strings.HasSuffix(linkHref, "/stargazers") {
				totalStars = parseCommaInt(a.Text())
			}
		})

		periodText := strings.TrimSpace(sel.Find("span.d-inline-block.float-sm-right").First().Text())
		periodStars := parseFirstInt(periodText)

		title := repoPath
		if desc != "" {
			title = fmt.Sprintf("%s — %s", repoPath, desc)
		}

		if cfg.MinStarsToday > 0 && periodStars < cfg.MinStarsToday {
			reports = append(reports, ingestion.ItemReport{
				Title:    title,
				URL:      repoURL,
				Category: category,
				Status:   "skipped",
				Reason:   fmt.Sprintf("period stars %d < min_stars_today %d", periodStars, cfg.MinStarsToday),
			})
			return
		}

		if p.scraper != nil && p.scraper.db != nil {
			if existing, err := p.scraper.db.GetScrapedItemFullByURL(repoURL); err == nil && existing != nil {
				reports = append(reports, ingestion.ItemReport{
					ItemID:   existing.ID,
					Title:    title,
					URL:      repoURL,
					Category: category,
					Status:   "kept_existing",
					Reason:   "仓库已在内容库中，跳过重复入库",
				})
				return
			}
		}

		var summaryParts []string
		if lang != "" {
			summaryParts = append(summaryParts, "Language: "+lang)
		}
		if totalStars > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("Stars: %d", totalStars))
		}
		if periodText != "" {
			summaryParts = append(summaryParts, periodText)
		}
		metaLine := strings.Join(summaryParts, " · ")

		summary := desc
		if metaLine != "" {
			if summary != "" {
				summary = summary + " (" + metaLine + ")"
			} else {
				summary = metaLine
			}
		}

		body := fmt.Sprintf("# %s\n\n%s\n\n- **Repository**: %s\n", repoPath, desc, repoURL)
		if lang != "" {
			body += fmt.Sprintf("- **Language**: %s\n", lang)
		}
		if totalStars > 0 {
			body += fmt.Sprintf("- **Total Stars**: %d\n", totalStars)
		}
		if periodText != "" {
			body += fmt.Sprintf("- **Trending (%s)**: %s\n", since, periodText)
		}

		metaMap := map[string]any{
			"platform":     "github_trending",
			"repo":         repoPath,
			"language":     lang,
			"total_stars":  totalStars,
			"period_stars": periodStars,
			"since":        since,
		}
		metaBytes, _ := json.Marshal(metaMap)

		origin := "GitHub Trending"
		if lang != "" {
			origin = "GitHub Trending · " + lang
		}

		now := time.Now()
		items = append(items, item.ScrapedItem{
			SourceID:       src.ID,
			OriginSource:   origin,
			Title:          title,
			URL:            repoURL,
			Summary:        summary,
			Content:        body,
			Category:       category,
			SourceCategory: src.Category,
			PublishedAt:    &now,
			Metadata:       string(metaBytes),
		})
		reports = append(reports, ingestion.ItemReport{
			Title:    title,
			URL:      repoURL,
			Category: category,
			Status:   "stored",
			Texts: []source.FetchTextResult{{
				Kind:   "content",
				Status: "stored",
				Source: "github_trending",
				URL:    repoURL,
				Chars:  len([]rune(body)),
			}},
		})
	})

	return &ingestion.FetchResult{
		Items:   items,
		Reports: reports,
	}, nil
}

func (p *GitHubTrendingProvider) buildTrendingURL(language, since, spoken string) string {
	base := strings.TrimRight(p.baseURL, "/")
	if base == "" {
		base = defaultGitHubTrendingBaseURL
	}
	path := "/trending"
	if lang := strings.TrimSpace(language); lang != "" {
		path += "/" + url.PathEscape(strings.ToLower(lang))
	}
	q := url.Values{}
	if since != "" {
		q.Set("since", since)
	}
	if sp := strings.TrimSpace(spoken); sp != "" {
		q.Set("spoken_language_code", sp)
	}
	if encoded := q.Encode(); encoded != "" {
		return base + path + "?" + encoded
	}
	return base + path
}

func parseGitHubTrendingConfig(raw string) GitHubTrendingConfig {
	var cfg GitHubTrendingConfig
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
		var generic map[string]any
		if json.Unmarshal([]byte(raw), &generic) == nil {
			if cfg.MinStarsToday == 0 {
				cfg.MinStarsToday = anyToInt(generic["min_stars_today"])
			}
			if cfg.MaxItems == 0 {
				cfg.MaxItems = anyToInt(generic["max_items"])
			}
		}
	}
	return cfg
}

var digitsRe = regexp.MustCompile(`[\d,]+`)

func parseCommaInt(raw string) int {
	m := digitsRe.FindString(strings.TrimSpace(raw))
	if m == "" {
		return 0
	}
	n, _ := strconv.Atoi(strings.ReplaceAll(m, ",", ""))
	return n
}

func parseFirstInt(raw string) int {
	return parseCommaInt(raw)
}
