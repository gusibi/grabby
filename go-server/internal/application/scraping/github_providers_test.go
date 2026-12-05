package scraping

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-server/internal/domain/source"
)

func TestGitHubTrendingProvider(t *testing.T) {
	const sampleHTML = `<!doctype html><html><body>
	<article class="Box-row">
	  <h2><a href="/gusibi/grabby">gusibi / grabby</a></h2>
	  <p>Local-first browser capture and custom AI feed reader</p>
	  <span itemprop="programmingLanguage">Go</span>
	  <a class="Link--muted" href="/gusibi/grabby/stargazers">1,250</a>
	  <span class="d-inline-block float-sm-right">320 stars today</span>
	</article>
	<article class="Box-row">
	  <h2><a href="/example/small-repo">example / small-repo</a></h2>
	  <p>Tiny helper tool</p>
	  <span itemprop="programmingLanguage">Go</span>
	  <a class="Link--muted" href="/example/small-repo/stargazers">45</a>
	  <span class="d-inline-block float-sm-right">12 stars today</span>
	</article>
	</body></html>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/trending/go") || r.URL.Query().Get("since") != "daily" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(sampleHTML))
	}))
	defer srv.Close()

	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)
	p := NewGitHubTrendingProvider(s)
	p.baseURL = srv.URL
	p.httpClient = srv.Client()
	if err := s.RegisterProvider(p); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}

	src := source.Source{
		ID:       "gh-trend-go",
		Name:     "GitHub Trending Go",
		Type:     "github_trending",
		Config:   `{"language":"go","since":"daily","min_stars_today":100}`,
		Category: "开源",
		Enabled:  1,
	}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil {
		t.Fatalf("RunSource github_trending: %v", err)
	}
	if added != 1 {
		t.Fatalf("expected 1 repo above min_stars_today, got %d", added)
	}

	stored, err := db.GetScrapedItemFullByURL(srv.URL + "/gusibi/grabby")
	if err != nil || stored == nil {
		t.Fatalf("expected stored repo, got %v, err=%v", stored, err)
	}
	if stored.OriginSource != "GitHub Trending · Go" {
		t.Fatalf("unexpected origin_source: %q", stored.OriginSource)
	}

	// Second run should deduplicate and add 0 new items.
	added2, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil {
		t.Fatalf("second RunSource: %v", err)
	}
	if added2 != 0 {
		t.Fatalf("expected 0 new items on second run, got %d", added2)
	}
}

func TestGitHubReleasesProvider(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/repos/golang/go/releases" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{
				"id": 101,
				"tag_name": "go1.27.4",
				"name": "Go 1.27.4",
				"body": "## What's Changed\n- Security fix in net/http",
				"html_url": "https://github.com/golang/go/releases/tag/go1.27.4",
				"draft": false,
				"prerelease": false,
				"published_at": "2026-12-05T08:00:00Z",
				"author": {"login": "gopherbot"}
			},
			{
				"id": 102,
				"tag_name": "go1.28.0-rc1",
				"name": "Go 1.28 RC1",
				"body": "Release candidate",
				"html_url": "https://github.com/golang/go/releases/tag/go1.28.0-rc1",
				"draft": false,
				"prerelease": true,
				"published_at": "2026-12-05T09:00:00Z",
				"author": {"login": "gopherbot"}
			}
		]`))
	}))
	defer srv.Close()

	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)
	p := NewGitHubReleasesProvider(s)
	p.apiBaseURL = srv.URL
	p.httpClient = srv.Client()
	if err := s.RegisterProvider(p); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}

	src := source.Source{
		ID:       "gh-rel-go",
		Name:     "Go Releases",
		Type:     "github_releases",
		Config:   `{"repos":"https://github.com/golang/go","token":"ghp_test123","include_prerelease":false}`,
		Category: "版本更新",
		Enabled:  1,
	}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil {
		t.Fatalf("RunSource github_releases: %v", err)
	}
	if seenAuth != "Bearer ghp_test123" {
		t.Fatalf("expected Bearer auth header, got %q", seenAuth)
	}
	if added != 1 {
		t.Fatalf("expected 1 stable release (prerelease excluded), got %d", added)
	}

	stored, err := db.GetScrapedItemFullByURL("https://github.com/golang/go/releases/tag/go1.27.4")
	if err != nil || stored == nil {
		t.Fatalf("expected stored release, got %v, err=%v", stored, err)
	}
	if stored.OriginSource != "GitHub · golang/go" {
		t.Fatalf("unexpected origin_source: %q", stored.OriginSource)
	}
	if !strings.Contains(stored.Content, "Security fix in net/http") {
		t.Fatalf("expected release notes in content, got %q", stored.Content)
	}

	// Second run sees no new version -> 0 added.
	added2, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil || added2 != 0 {
		t.Fatalf("expected 0 new releases on second run, got added=%d err=%v", added2, err)
	}
}
