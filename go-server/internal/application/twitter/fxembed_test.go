package twitter

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-server/internal/domain/capture"
)

func newFxEmbedTestServer(t *testing.T, handler http.HandlerFunc) *FxEmbedClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewFxEmbedClient(srv.URL)
}

func TestFxEmbedSearchParsesStatuses(t *testing.T) {
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2/search" || r.URL.Query().Get("q") != "ai agents" || r.URL.Query().Get("feed") != "top" {
			t.Errorf("unexpected request: %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"code": 200,
			"results": [
				{
					"type": "status",
					"id": "9001",
					"url": "https://x.com/alice/status/9001",
					"text": "AI agents update https://blog.example.com/post",
					"created_at": "Wed Nov 25 10:00:00 +0000 2026",
					"likes": 42,
					"reposts": 7,
					"replies": 3,
					"quotes": 2,
					"views": 1234,
					"author": {"screen_name": "alice", "name": "Alice"},
					"media": {"photos": [{"url": "https://pbs.twimg.com/media/a.jpg"}]}
				},
				{
					"type": "status",
					"id": "9002",
					"url": "https://x.com/writer/status/9002",
					"text": "Read this https://x.com/i/article/555",
					"author": {"screen_name": "writer", "name": "Writer"},
					"article": {"id": "555", "title": "Deep Dive", "preview_text": "preview body"}
				},
				{"type": "tombstone", "id": "9003", "reason": "deleted"}
			],
			"cursor": {"top": null, "bottom": null}
		}`))
	})

	res, err := client.Search(context.Background(), "ai agents", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res.Tweets) != 2 {
		t.Fatalf("tweets = %d, want 2: %+v", len(res.Tweets), res.Tweets)
	}
	first := res.Tweets[0]
	if first.ID != "9001" || first.Author != "alice" || first.AuthorName != "Alice" {
		t.Errorf("identity mismatch: %+v", first)
	}
	if first.FavoriteCount != 42 || first.RetweetCount != 7 || first.ReplyCount != 3 || first.QuoteCount != 2 || first.ViewCount != 1234 {
		t.Errorf("counters mismatch: %+v", first)
	}
	if len(first.Media) != 1 || first.Media[0] != "https://pbs.twimg.com/media/a.jpg" {
		t.Errorf("media = %v", first.Media)
	}
	if len(first.Links) != 1 || first.Links[0] != "https://blog.example.com/post" {
		t.Errorf("links = %v", first.Links)
	}
	if res.Stats.Provider != "fxembed" || res.Stats.Tweets != 2 {
		t.Errorf("stats = %+v", res.Stats)
	}

	second := res.Tweets[1]
	if !second.IsArticle || second.ArticleTitle != "Deep Dive" || second.ArticleText != "preview body" || second.ArticleURL != "https://x.com/i/article/555" {
		t.Errorf("article tweet mismatch: %+v", second)
	}
}

func TestFxEmbedProfileStatusesPaginates(t *testing.T) {
	pages := 0
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2/profile/alice/statuses" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		pages++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			_, _ = w.Write([]byte(`{"code":200,"results":[{"type":"status","id":"1","text":"one","author":{"screen_name":"alice"}}],"cursor":{"bottom":"next"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":200,"results":[{"type":"status","id":"2","text":"two","author":{"screen_name":"alice"}}],"cursor":{"bottom":null}}`))
	})

	res, err := client.ProfileStatuses(context.Background(), "@alice", 10)
	if err != nil {
		t.Fatalf("ProfileStatuses: %v", err)
	}
	if pages != 2 || len(res.Tweets) != 2 || res.Tweets[0].ID != "1" || res.Tweets[1].ID != "2" {
		t.Fatalf("pages=%d tweets=%+v", pages, res.Tweets)
	}
}

func TestFxEmbedStatusParsesSinglePost(t *testing.T) {
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2/status/20" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":200,"status":{"type":"status","id":"20","url":"https://x.com/jack/status/20","text":"just setting up my twttr","created_at":"Tue Mar 21 20:50:14 +0000 2006","likes":326900,"author":{"screen_name":"jack","name":"jack"}}}`))
	})
	res, err := client.Status(context.Background(), "20")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(res.Tweets) != 1 || res.Tweets[0].ID != "20" || res.Tweets[0].FavoriteCount != 326900 {
		t.Fatalf("tweets = %+v", res.Tweets)
	}
}

func TestFxEmbedRateLimitedError(t *testing.T) {
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":429,"message":"Rate limit exceeded"}`))
	})
	_, err := client.Search(context.Background(), "ai", 5)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !errors.Is(err, ErrFxEmbedRateLimited) {
		t.Errorf("error should match ErrFxEmbedRateLimited: %v", err)
	}
	if !strings.Contains(err.Error(), "额度受限") {
		t.Errorf("error should mention quota limit: %v", err)
	}
}

type searchSender struct {
	calls int
}

func (s *searchSender) ResolveBrowserConnID(string) (string, error) { return "conn-1", nil }

func (s *searchSender) SendMessage(_ context.Context, req *capture.BrowserRequest, _ string) (*capture.BrowserResponse, error) {
	s.calls++
	return &capture.BrowserResponse{
		Success: true,
		Result: capture.PageResult{Items: []any{map[string]any{
			"url":  "https://x.com/i/api/graphql/abc/SearchTimeline?variables=...",
			"body": sampleBody,
		}}},
	}, nil
}

func TestSearchDetailedPrefersFxEmbedWhenConfigured(t *testing.T) {
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"results":[{"type":"status","id":"777","text":"from fxembed","author":{"screen_name":"api","name":"API"}}]}`))
	})
	sender := &searchSender{}
	res, err := SearchDetailed(context.Background(), sender, nil, "ai", Options{FxEmbed: client})
	if err != nil {
		t.Fatalf("SearchDetailed: %v", err)
	}
	if sender.calls != 0 {
		t.Errorf("browser should not be called when FxEmbed succeeds, calls=%d", sender.calls)
	}
	if len(res.Tweets) != 1 || res.Tweets[0].ID != "777" || res.Stats.Provider != "fxembed" {
		t.Fatalf("result = %+v", res)
	}
}

func TestSearchDetailedFallsBackToBrowserOnRateLimit(t *testing.T) {
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":429,"message":"Rate limit exceeded"}`))
	})
	sender := &searchSender{}
	res, err := SearchDetailed(context.Background(), sender, nil, "ai", Options{FxEmbed: client})
	if err != nil {
		t.Fatalf("SearchDetailed should fall back to browser: %v", err)
	}
	if sender.calls != 1 {
		t.Errorf("browser fallback calls = %d, want 1", sender.calls)
	}
	if len(res.Tweets) != 2 {
		t.Fatalf("fallback tweets = %d, want 2", len(res.Tweets))
	}
	if res.Stats.Provider != "browser_fallback" || !strings.Contains(res.Stats.FallbackReason, "额度受限") {
		t.Errorf("stats = %+v", res.Stats)
	}
}

func TestSearchDetailedFallsBackToBrowserOnEmptyFxEmbed(t *testing.T) {
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"results":[]}`))
	})
	sender := &searchSender{}
	res, err := SearchDetailed(context.Background(), sender, nil, "ai", Options{FxEmbed: client})
	if err != nil {
		t.Fatalf("SearchDetailed: %v", err)
	}
	if sender.calls != 1 || len(res.Tweets) != 2 {
		t.Fatalf("expected browser fallback, calls=%d tweets=%d", sender.calls, len(res.Tweets))
	}
}

func TestProfileDetailedFallsBackWhenBrowserUnavailable(t *testing.T) {
	client := newFxEmbedTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":429,"message":"Rate limit exceeded"}`))
	})
	_, err := ProfileDetailed(context.Background(), nil, nil, "alice", Options{FxEmbed: client})
	if err == nil {
		t.Fatal("expected an error when both FxEmbed and browser are unavailable")
	}
	if !strings.Contains(err.Error(), "FxEmbed") || !strings.Contains(err.Error(), "browser not available") {
		t.Errorf("error should explain both failures: %v", err)
	}
}
