package plugin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

type monidTransport func(*http.Request) (*http.Response, error)

func (f monidTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMonid(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "plugins", "monid.js"))
	if err != nil {
		t.Fatal(err)
	}
	code := string(raw)
	m, err := ParseManifest(code)
	if err != nil || m.Type != "monid" || len(m.Permissions) != 1 || m.Permissions[0] != "domain:api.monid.ai" {
		t.Fatal("manifest", err)
	}
	for _, tc := range []struct {
		mode, endpoint, query, output, platform string
		paid                                    bool
	}{
		{"youtube", "/free/youtube/search", "AI tools", `{"data":{"videos":[{"title":"AI","videoId":"v1","views":320,"author":{"handle":"@alex"}}]}}`, "YouTube", false},
		{"channel", "/free/youtube/channel-videos", "@alex", `[{"title":"Test","url":"https://youtu.be/demo","postedAt":"2026-01-01"}]`, "YouTube", false},
		{"tiktok", "/free/tiktok/search", "AI", `{"items":[{"url":"https://www.tiktok.com/@alex/video/1","text":"demo","likes":34}]}`, "TikTok", false},
		{"community", "/free/reddit/subreddit-posts", "r/demo", `[{"title":"Community","url":"https://www.reddit.com/r/test","likes":29}]`, "Reddit", false},
		{"reddit", "/free/reddit/search", "agent", `{"data":{"children":[{"kind":"t3","data":{"title":"Tool","permalink":"/r/demo/comments/id","score":10}}]}}`, "Reddit", false},
		{"x", "/users/tweets", "@demo", `{"tweets":[{"url":"https://x.com/demo/status/1","text":"Update","stats":{"views":42}}]}`, "X", true},
		{"rednote", "/rednote.search", "AI", `{"notes":[{"noteId":"n","title":"Demo","collectCount":32}]}`, "小红书", true},
		{"douyin", "/api/v1/douyin/search/fetch_general_search_v2", "AI", `{"data":{"business_data":[{"data":{"aweme_info":{"aweme_id":"123","desc":"Video","statistics":{"digg_count":42}}}}]}}`, "抖音", true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			store := &mockStore{settings: map[string]string{}}
			calls := 0
			client := &http.Client{Transport: monidTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Scheme != "https" || r.URL.Host != "api.monid.ai" || r.Header.Get("Authorization") != "Bearer dummy" {
					t.Fatal("unexpected host or auth")
				}
				var payload map[string]any
				if r.Method == "POST" {
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["endpoint"] != tc.endpoint {
						t.Fatal("bad payload", err)
					}
				}
				status, body := 200, ""
				switch r.URL.Path {
				case "/v1/inspect":
					b, _ := json.Marshal(payload)
					body = string(b)
				case "/v1/run":
					if payload["maxCost"] != float64(0) && !tc.paid || tc.paid && payload["maxCost"] != 0.02 {
						t.Fatal("invalid budget")
					}
					if tc.mode == "youtube" {
						status = 202
						body = `{"runId":"run_1","status":"RUNNING"}`
					} else {
						body = `{"status":"COMPLETED","providerResponse":{"httpStatus":200,"data":` + tc.output + `}}`
					}
				case "/v1/runs/run_1":
					body = `{"status":"COMPLETED","output":` + tc.output + `}`
				default:
					t.Fatal("unexpected route")
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
			})}
			deps := HostDeps{Store: store, HTTPClient: client}
			cfg := map[string]any{"api_key": "dummy", "query": tc.query, "mode": tc.mode}
			execute := func() (*ingestion.FetchResult, error) {
				b, _ := json.Marshal(cfg)
				res, logs, err := ExecutePlugin(context.Background(), code, m, source.Source{ID: "fixture", Config: string(b)}, deps)
				if strings.Contains(strings.Join(logs, ""), "dummy") {
					t.Fatal("logged key")
				}
				return res, err
			}
			if tc.paid {
				if _, err := execute(); err == nil || calls != 0 {
					t.Fatal("unapproved paid request")
				}
			}
			cfg["max_cost"] = "0.02"
			result, err := execute()
			if err != nil {
				t.Fatal(err)
			}
			if tc.mode == "youtube" {
				if result.Health == nil || !result.Health.Pending || result.Health.State != "warning" {
					t.Fatal("missing pending status")
				}
				result, err = execute()
				if calls != 3 {
					t.Fatal("repeated run")
				}
			}
			if err != nil || len(result.Items) != 1 {
				t.Fatal("missing item", err)
			}
			it := result.Items[0]
			met := curation.ReadMetrics(curation.PublicMetrics(it.Metadata), it.URL)
			if met.Platform != tc.platform || tc.mode == "youtube" && (met.Views != 320 || met.Author != "alex") || tc.mode == "rednote" && met.Saves != 32 {
				t.Fatal(met)
			}
		})
	}
}

func TestMonidFailures(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "plugins", "monid.js"))
	if err != nil {
		t.Fatal(err)
	}
	code := string(raw)
	m, err := ParseManifest(code)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status         int
		body, expected string
	}{
		{401, `{"message":"dummy-secret"}`, "授权失败"}, {429, "", "额度"},
		{200, `{"status":"BLOCKED"}`, "阻止"},
		{200, `{"status":"COMPLETED","providerResponse":{"httpStatus":503}}`, "503"},
		{200, `{"status":"COMPLETED","output":{"unknown":true}}`, "结果列表"},
	} {
		deps := HostDeps{HTTPClient: &http.Client{Transport: monidTransport(func(r *http.Request) (*http.Response, error) {
			status, body := tc.status, tc.body
			if r.URL.Path == "/v1/inspect" {
				status = 200
				body = `{"provider":"sft","endpoint":"/free/youtube/search"}`
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
		})}}
		_, _, err := ExecutePlugin(context.Background(), code, m, source.Source{Config: `{"api_key":"dummy-secret","query":"demo"}`}, deps)
		if err == nil || !strings.Contains(err.Error(), tc.expected) || strings.Contains(err.Error(), "dummy-secret") {
			t.Fatal("unexpected error handling", tc.status)
		}
	}
}
