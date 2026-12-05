package scraping

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

const (
	defaultGitHubAPIBaseURL = "https://api.github.com"
	defaultReleasesPerRepo  = 5
)

// GitHubReleasesConfig controls a GitHub Releases monitoring source.
type GitHubReleasesConfig struct {
	Repos             string `json:"repos,omitempty"`              // comma/newline separated owner/repo or GitHub URLs
	Token             string `json:"token,omitempty"`              // optional GitHub PAT for higher limits / private repos
	IncludePrerelease bool   `json:"include_prerelease,omitempty"` // include pre-releases
	MaxPerRepo        int    `json:"max_per_repo,omitempty"`       // default 5
}

type githubReleaseAPI struct {
	ID          int64     `json:"id"`
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	CreatedAt   time.Time `json:"created_at"`
	PublishedAt time.Time `json:"published_at"`
	Author      struct {
		Login string `json:"login"`
	} `json:"author"`
}

// GitHubReleasesProvider monitors one or more GitHub repositories for new
// version releases via the GitHub REST API and pushes release notes into the
// unified Grabby feed.
type GitHubReleasesProvider struct {
	scraper    *Scraper
	apiBaseURL string
	httpClient *http.Client
}

func NewGitHubReleasesProvider(s *Scraper) *GitHubReleasesProvider {
	return &GitHubReleasesProvider{
		scraper:    s,
		apiBaseURL: defaultGitHubAPIBaseURL,
		httpClient: &http.Client{Timeout: defaultGitHubHTTPTimeout},
	}
}

func (p *GitHubReleasesProvider) Descriptor() ingestion.ProviderDescriptor {
	return ingestion.ProviderDescriptor{
		Type:            "github_releases",
		Name:            "GitHub Releases",
		Description:     "Track version updates and release notes for one or more GitHub repositories.",
		RequiresBrowser: false,
		DefaultCategory: "release",
		URLRequired:     false,
		URLPlaceholder:  "https://github.com/owner/repo (or list multiple repos below)",
		ConfigSchema: []ingestion.FieldSpec{
			{
				Key:         "repos",
				Label:       "Repositories",
				Type:        ingestion.FieldString,
				Placeholder: "golang/go, anthropics/claude-code",
				HelpText:    "Comma-separated owner/repo list (or leave blank to use the URL above).",
			},
			{
				Key:     "include_prerelease",
				Label:   "Include pre-releases",
				Type:    ingestion.FieldBool,
				Default: false,
			},
			{
				Key:         "token",
				Label:       "GitHub Token",
				Type:        ingestion.FieldString,
				Placeholder: "Optional PAT (higher rate limit / private repos)",
				Advanced:    true,
			},
			{
				Key:         "max_per_repo",
				Label:       "Max releases per repo",
				Type:        ingestion.FieldInt,
				Default:     defaultReleasesPerRepo,
				Placeholder: "5",
				Advanced:    true,
			},
		},
	}
}

func (p *GitHubReleasesProvider) ValidateConfig(_ json.RawMessage) error {
	return nil
}

func (p *GitHubReleasesProvider) Fetch(ctx context.Context, req ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	src := req.Source
	cfg := parseGitHubReleasesConfig(src.Config)

	repos := parseGitHubRepoList(cfg.Repos, src.URL)
	if len(repos) == 0 {
		return nil, fmt.Errorf("at least one GitHub repository (owner/repo or URL) is required")
	}

	maxPerRepo := cfg.MaxPerRepo
	if maxPerRepo <= 0 {
		maxPerRepo = defaultReleasesPerRepo
	}

	category := strings.TrimSpace(src.DefaultCategory)
	if category == "" || category == "auto" {
		category = "release"
	}

	items := make([]item.ScrapedItem, 0, len(repos)*maxPerRepo)
	reports := make([]ingestion.ItemReport, 0, len(repos)*maxPerRepo)
	var firstErr error

	for _, repo := range repos {
		releases, err := p.fetchRepoReleases(ctx, repo, maxPerRepo, cfg.Token)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			reports = append(reports, ingestion.ItemReport{
				Title:      repo,
				URL:        "https://github.com/" + repo + "/releases",
				Category:   category,
				Status:     "failed",
				Reason:     err.Error(),
				ErrorStage: "access",
			})
			continue
		}

		for _, rel := range releases {
			if rel.Draft {
				continue
			}
			if rel.Prerelease && !cfg.IncludePrerelease {
				continue
			}
			relURL := strings.TrimSpace(rel.HTMLURL)
			if relURL == "" {
				relURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, url.PathEscape(rel.TagName))
			}

			title := fmt.Sprintf("%s %s", repo, rel.TagName)
			if name := strings.TrimSpace(rel.Name); name != "" && !strings.EqualFold(name, rel.TagName) {
				title = fmt.Sprintf("%s %s — %s", repo, rel.TagName, name)
			}

			if p.scraper != nil && p.scraper.db != nil {
				if existing, err := p.scraper.db.GetScrapedItemFullByURL(relURL); err == nil && existing != nil {
					reports = append(reports, ingestion.ItemReport{
						ItemID:   existing.ID,
						Title:    title,
						URL:      relURL,
						Category: category,
						Status:   "kept_existing",
						Reason:   "该版本已记录，跳过重复推送",
					})
					continue
				}
			}

			pub := rel.PublishedAt
			if pub.IsZero() {
				pub = rel.CreatedAt
			}
			if pub.IsZero() {
				pub = time.Now()
			}

			body := strings.TrimSpace(rel.Body)
			if body == "" {
				body = fmt.Sprintf("Released **%s** for `%s`.\n\nView on GitHub: %s", rel.TagName, repo, relURL)
			}
			summary := body
			if len([]rune(summary)) > 260 {
				summary = string([]rune(summary)[:260]) + "..."
			}

			metaMap := map[string]any{
				"platform":   "github_releases",
				"repo":       repo,
				"tag":        rel.TagName,
				"prerelease": rel.Prerelease,
				"author":     rel.Author.Login,
			}
			metaBytes, _ := json.Marshal(metaMap)

			items = append(items, item.ScrapedItem{
				SourceID:       src.ID,
				OriginSource:   "GitHub · " + repo,
				Title:          title,
				URL:            relURL,
				Summary:        summary,
				Content:        body,
				Category:       category,
				SourceCategory: src.Category,
				PublishedAt:    &pub,
				Metadata:       string(metaBytes),
			})
			reports = append(reports, ingestion.ItemReport{
				Title:    title,
				URL:      relURL,
				Category: category,
				Status:   "stored",
				Texts: []source.FetchTextResult{{
					Kind:   "content",
					Status: "stored",
					Source: "github_releases",
					URL:    relURL,
					Chars:  len([]rune(body)),
				}},
			})
		}
	}

	if len(items) == 0 && len(reports) > 0 && firstErr != nil {
		return nil, firstErr
	}
	return &ingestion.FetchResult{
		Items:   items,
		Reports: reports,
	}, nil
}

func (p *GitHubReleasesProvider) fetchRepoReleases(ctx context.Context, repo string, perPage int, token string) ([]githubReleaseAPI, error) {
	base := strings.TrimRight(p.apiBaseURL, "/")
	if base == "" {
		base = defaultGitHubAPIBaseURL
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases?per_page=%d", base, repo, perPage)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("User-Agent", "Grabby/1.0 (+https://github.com/gusibi/grabby)")
	httpReq.Header.Set("Accept", "application/vnd.github+json")
	if t := strings.TrimSpace(token); t != "" {
		httpReq.Header.Set("Authorization", "Bearer "+t)
	}

	client := p.httpClient
	if client == nil {
		client = &http.Client{Timeout: defaultGitHubHTTPTimeout}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("fetch releases for %s: %w", repo, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("github API %d for %s (unauthorized or rate limited; configure a GitHub token)", resp.StatusCode, repo)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github API HTTP %d for %s", resp.StatusCode, repo)
	}

	var releases []githubReleaseAPI
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("decode releases for %s: %w", repo, err)
	}
	return releases, nil
}

func parseGitHubReleasesConfig(raw string) GitHubReleasesConfig {
	var cfg GitHubReleasesConfig
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
		var generic map[string]any
		if json.Unmarshal([]byte(raw), &generic) == nil {
			if cfg.MaxPerRepo == 0 {
				cfg.MaxPerRepo = anyToInt(generic["max_per_repo"])
			}
		}
	}
	return cfg
}

func parseGitHubRepoList(reposField, fallbackURL string) []string {
	raw := strings.TrimSpace(reposField)
	if raw == "" {
		raw = strings.TrimSpace(fallbackURL)
	}
	if raw == "" {
		return nil
	}
	raw = strings.ReplaceAll(raw, "，", ",")
	raw = strings.ReplaceAll(raw, "\n", ",")
	parts := strings.Split(raw, ",")

	seen := map[string]struct{}{}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if repo := normalizeGitHubRepo(part); repo != "" {
			key := strings.ToLower(repo)
			if _, dup := seen[key]; !dup {
				seen[key] = struct{}{}
				out = append(out, repo)
			}
		}
	}
	return out
}

func normalizeGitHubRepo(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		s = strings.Trim(u.Path, "/")
	}
	s = strings.TrimSuffix(s, ".git")
	segs := strings.Split(strings.Trim(s, "/"), "/")
	if len(segs) < 2 || segs[0] == "" || segs[1] == "" {
		return ""
	}
	return segs[0] + "/" + segs[1]
}
