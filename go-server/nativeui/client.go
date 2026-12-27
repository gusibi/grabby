package nativeui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"go-server/internal/config"
	"go-server/internal/domain/item"
)

// Client is the loopback HTTP client the native UI uses. Every request comes
// from 127.0.0.1, which the desktop server trusts without a token.
type Client struct {
	base   string
	hc     *http.Client
	hcLong *http.Client
}

func NewClient(base string) *Client {
	return &Client{
		base:   strings.TrimRight(base, "/"),
		hc:     &http.Client{Timeout: 30 * time.Second},
		hcLong: &http.Client{Timeout: 5 * time.Minute},
	}
}

func (c *Client) get(path string, out any) error {
	return c.do(http.MethodGet, path, nil, out)
}

func (c *Client) post(path string, body any, out any) error {
	return c.do(http.MethodPost, path, body, out)
}

func (c *Client) put(path string, body any, out any) error {
	return c.do(http.MethodPut, path, body, out)
}

func (c *Client) del(path string, out any) error {
	return c.do(http.MethodDelete, path, nil, out)
}

// postLong sends a request that may run for minutes, as AI translation of a
// long article does.
func (c *Client) postLong(path string, body any, out any) error {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	return c.doWith(c.hcLong, http.MethodPost, path, raw, out)
}

func (c *Client) do(method, path string, body any, out any) error {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	return c.doWith(c.hc, method, path, raw, out)
}

func (c *Client) doWith(hc *http.Client, method, path string, body []byte, out any) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return err
	}
	applyDesktopClientHeaders(req)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var e struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := e.Error
		if msg == "" {
			msg = e.Detail
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("%s", msg)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s", tr("Could not parse the response: %s", err))
	}
	return nil
}

// rawGet returns the response body untouched, for the config export download.
// applyDesktopClientHeaders attaches the embedded server's per-process UI
// token, which keeps the native window working when the public HTTP API
// service is switched off.
func applyDesktopClientHeaders(req *http.Request) {
	if token := os.Getenv("GRABBY_DESKTOP_INTERNAL_TOKEN"); token != "" {
		req.Header.Set(config.InternalTokenHeader, token)
	}
}

func (c *Client) rawGet(path string) ([]byte, http.Header, error) {
	req, err := http.NewRequest(http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, nil, err
	}
	applyDesktopClientHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, nil, fmt.Errorf("%s", strings.TrimSpace(string(raw)))
	}
	return raw, resp.Header, nil
}

// exportAllTo streams the full data export to path. It writes through a
// temporary file first so a failed download never leaves a half-written
// backup where the user put it.
func (c *Client) exportAllTo(path string) error {
	req, err := http.NewRequest(http.MethodGet, c.base+"/api/data/export", nil)
	if err != nil {
		return err
	}
	applyDesktopClientHeaders(req)
	resp, err := c.hcLong.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("%s", strings.TrimSpace(string(raw)))
	}
	tmp := path + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// wipeData deletes collected content and fetch history, keeping the AI
// configuration and the source definitions.
func (c *Client) wipeData() error {
	return c.post("/api/data/wipe", map[string]any{}, nil)
}

// rawPost sends an already encoded document, as the config importer takes.
func (c *Client) rawPost(path string, body []byte, out any) error {
	req, err := http.NewRequest(http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	applyDesktopClientHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var e struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := e.Error
		if msg == "" {
			msg = e.Detail
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return fmt.Errorf("%s", msg)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func q(s string) string { return url.QueryEscape(s) }

// port is the local port the client talks to, used by the UI before the
// desktop settings have loaded.
func (c *Client) port() int {
	u, err := url.Parse(c.base)
	if err != nil {
		return 0
	}
	p, _ := strconv.Atoi(u.Port())
	return p
}

// --- endpoint helpers ---

func (c *Client) sourceProviders() ([]ProviderDescriptor, error) {
	var out []ProviderDescriptor
	err := c.get("/api/sources/providers", &out)
	return out, err
}

func (c *Client) health() (Health, error) {
	var h Health
	err := c.get("/open/api/health", &h)
	return h, err
}

func (c *Client) stats() (Stats, error) {
	var s Stats
	err := c.get("/open/api/stats", &s)
	return s, err
}

func (c *Client) browsers() (BrowserList, error) {
	var b BrowserList
	err := c.get("/api/browsers", &b)
	return b, err
}

func (c *Client) aiCategories() ([]AICategory, error) {
	var e CategoriesEnvelope
	err := c.get("/open/api/ai/categories", &e)
	return e.Categories, err
}

func (c *Client) dailyList(limit int) ([]ReportListItem, error) {
	var e ReportList
	err := c.get(fmt.Sprintf("/open/api/ai/daily/list?limit=%d", limit), &e)
	return e.Reports, err
}

func (c *Client) sources() ([]Source, error) {
	var s []Source
	err := c.get("/api/sources", &s)
	return s, err
}

func (c *Client) logs(sourceID string) ([]FetchLog, error) {
	var l []FetchLog
	path := "/api/logs"
	if sourceID != "" {
		path += "?source_id=" + q(sourceID)
	}
	err := c.get(path, &l)
	return l, err
}

func (c *Client) logDetail(id int64) (FetchLogDetail, error) {
	var d FetchLogDetail
	err := c.get(fmt.Sprintf("/api/logs/%d", id), &d)
	return d, err
}

func (c *Client) captures() ([]ExtractRecord, error) {
	var e ExtractList
	err := c.get("/api/captures/extract?limit=20", &e)
	return e.Items, err
}

func (c *Client) captureLogs(limit int) ([]CaptureLog, error) {
	var e CaptureLogList
	if limit <= 0 {
		limit = 50
	}
	err := c.get(fmt.Sprintf("/api/captures/logs?limit=%d", limit), &e)
	return e.Items, err
}

func (c *Client) aiSettings() (*AISettings, error) {
	var e AISettingsEnvelope
	if err := c.get("/api/ai/settings", &e); err != nil {
		return nil, err
	}
	return e.Settings, nil
}

func (c *Client) aiStats() (AIStats, error) {
	var s AIStats
	err := c.get("/open/api/ai/stats", &s)
	return s, err
}

func (c *Client) aiUsage() (*AIUsage, error) {
	var e UsageEnvelope
	if err := c.get("/api/ai/usage?days=7", &e); err != nil {
		return nil, err
	}
	return e.Summary, nil
}

func (c *Client) desktopSettings() (DesktopSettings, error) {
	var d DesktopSettings
	err := c.get("/api/desktop/settings", &d)
	return d, err
}

func (c *Client) asrEnv() (*ASREnv, error) {
	var e ASREnvEnvelope
	if err := c.get("/open/api/asr/env", &e); err != nil {
		return nil, err
	}
	return e.Env, nil
}

func (c *Client) item(id int64) (ItemDetail, error) {
	var d ItemDetail
	err := c.get(fmt.Sprintf("/open/api/items/%d", id), &d)
	return d, err
}

func (c *Client) analysis(id int64) (*Analysis, error) {
	var e AnalysisEnvelope
	if err := c.get(fmt.Sprintf("/open/api/ai/analysis/%d", id), &e); err != nil {
		return nil, err
	}
	return e.Analysis, nil
}

func (c *Client) daily(date, typ string) (DailyReport, error) {
	path := "/open/api/ai/daily?date=" + q(date) + "&type=" + q(typ)
	var d DailyReport
	if err := c.get(path, &d); err != nil {
		return d, err
	}
	// JSON reports are a document at the top level, not a markdown string in
	// "content"; keep the raw body so the view can pretty-print it.
	if d.Format == "json" && d.Content == "" {
		if raw, _, err := c.rawGet(path); err == nil {
			d.Content = string(raw)
		}
	}
	return d, nil
}

// waitForDaily polls until a report generated after since is available, or the
// timeout passes. Generation is queued, not run inline, so the previous report
// keeps being served for a while after the request returns.
func (c *Client) waitForDaily(date, typ string, since time.Time, timeout time.Duration) (DailyReport, error) {
	deadline := time.Now().Add(timeout)
	var last DailyReport
	var lastErr error
	for {
		report, err := c.daily(date, typ)
		if err == nil {
			last = report
			lastErr = nil
			if report.Success {
				if generated, parseErr := time.Parse(time.RFC3339Nano, report.GeneratedAt); parseErr == nil && generated.After(since) {
					return report, nil
				}
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return last, fmt.Errorf("%s", tr("Timed out waiting for the digest: %s", lastErr))
			}
			return last, fmt.Errorf("%s", tr("Timed out waiting for the digest. Refresh in a moment to check."))
		}
		time.Sleep(2 * time.Second)
	}
}

func subscriptionParams(filter Filter) string {
	if filter.Group != nil {
		return "&subscription_group=" + q(*filter.Group)
	}
	if filter.Only {
		return "&subscriptions_only=1"
	}
	return ""
}

func (c *Client) items(filter Filter, cursor string) (ItemsPage, error) {
	path := "/open/api/items?limit=" + fmt.Sprint(filter.limit()) + "&include_content=0" + subscriptionParams(filter)
	if cursor != "" {
		path += "&cursor=" + q(cursor)
	}
	switch filter.Mode {
	case "unread":
		path += "&read_status=0"
	case "starred":
		path += "&starred=1"
	case "read_later":
		path += "&read_status=2"
	}
	if filter.Query != "" {
		path += "&q=" + q(filter.Query)
	}
	if filter.Category != "" {
		path += "&category=" + q(filter.Category)
	}
	if filter.ContentType != "" {
		path += "&content_type=" + q(filter.ContentType)
	}
	if filter.SourceCategory != "" {
		path += "&source_category=" + q(filter.SourceCategory)
	}
	if filter.SourceID != "" {
		path += "&source_id=" + q(filter.SourceID)
	}
	if filter.Since != "" {
		path += "&since=" + q(filter.Since)
	}
	var p ItemsPage
	err := c.get(path, &p)
	return p, err
}

func (c *Client) qualityItems(filter Filter, cursor string) (ItemsPage, error) {
	path := "/open/api/ai/items?limit=" + fmt.Sprint(filter.limit()) + "&include_content=0&score_min=" + fmt.Sprint(max(1, filter.ScoreMin)) + subscriptionParams(filter)
	if cursor != "" {
		path += "&cursor=" + q(cursor)
	}
	if filter.AICategory != "" {
		path += "&category=" + q(filter.AICategory)
	}
	if filter.SourceCategory != "" {
		path += "&source_category=" + q(filter.SourceCategory)
	}
	if filter.SourceID != "" {
		path += "&source_id=" + q(filter.SourceID)
	}
	if filter.ContentType != "" {
		path += "&content_type=" + q(filter.ContentType)
	}
	if filter.Since != "" {
		path += "&since=" + q(filter.Since)
	}
	var p ItemsPage
	err := c.get(path, &p)
	return p, err
}

func (c *Client) markReadStatus(id int64, status int) error {
	return c.post(fmt.Sprintf("/api/items/%d/read", id), map[string]int{"read_status": status}, nil)
}

func (c *Client) star(id int64, starred bool) error {
	v := 0
	if starred {
		v = 1
	}
	return c.post(fmt.Sprintf("/api/items/%d/star", id), map[string]int{"starred": v}, nil)
}

func (c *Client) reanalyze(id int64) (*Analysis, error) {
	var result AnalysisEnvelope
	err := c.postLong(fmt.Sprintf("/api/ai/reanalyze/%d", id), map[string]any{}, &result)
	return result.Analysis, err
}

func (c *Client) generateDailyPodcast(date, reportType string) error {
	return c.postLong("/api/ai/daily/podcast/generate", map[string]string{
		"date":        date,
		"report_type": reportType,
	}, nil)
}

func (c *Client) publishDailyPodcast(date, reportType string) error {
	return c.postLong("/api/ai/daily/podcast/publish", map[string]string{
		"date":        date,
		"report_type": reportType,
	}, nil)
}

type TTSTestResult struct {
	Success         bool   `json:"success"`
	Provider        string `json:"provider"`
	Voice           string `json:"voice"`
	AudioBytes      int    `json:"audio_bytes"`
	DurationSeconds int    `json:"duration_seconds"`
}

func (c *Client) testTTS(s *AISettings) (TTSTestResult, error) {
	var res TTSTestResult
	err := c.postLong("/api/ai/tts/test", s, &res)
	return res, err
}

func (c *Client) testR2(s *AISettings) error {
	return c.postLong("/api/ai/r2/test", s, nil)
}

func (c *Client) taskLogs(taskType, date, reportType string, limit int) ([]TaskLog, error) {
	path := fmt.Sprintf("/api/ai/task-logs?limit=%d", limit)
	if taskType != "" && taskType != "all" {
		path += "&type=" + q(taskType)
	}
	if date != "" {
		path += "&date=" + q(date) + "&report_type=" + q(reportType)
	}
	var e TaskLogsEnvelope
	err := c.get(path, &e)
	return e.Logs, err
}

func (c *Client) translate(id int64, title, target string, blocks []string) (TranslationResult, error) {
	var r struct {
		Success      bool     `json:"success"`
		Title        string   `json:"title"`
		Translations []string `json:"translations"`
		ModelUsed    string   `json:"model_used"`
	}
	err := c.postLong("/api/ai/translate", map[string]any{
		"item_id":         id,
		"title":           title,
		"target_language": target,
		"blocks":          blocks,
	}, &r)
	return TranslationResult{Title: r.Title, Translations: r.Translations, ModelUsed: r.ModelUsed}, err
}

// streamChat reads the SSE answer of /api/ai/chat, calling onDelta for each
// text chunk and returning the model that answered. It does not use the
// default client timeout because a long answer can take minutes.
func (c *Client) streamChat(ctx context.Context, id int64, messages []ChatMessage, onDelta func(string)) (string, error) {
	body, err := json.Marshal(map[string]any{"item_id": id, "messages": messages})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/ai/chat", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	applyDesktopClientHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	hc := &http.Client{Timeout: 10 * time.Minute}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var e struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := e.Error
		if msg == "" {
			msg = e.Detail
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		if msg == "" {
			msg = resp.Status
		}
		return "", fmt.Errorf("%s", msg)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	var model string
	gotDone := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		var ev struct {
			Delta     string `json:"delta"`
			Error     string `json:"error"`
			Done      bool   `json:"done"`
			ModelUsed string `json:"model_used"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue
		}
		if ev.Error != "" {
			return "", fmt.Errorf("%s", ev.Error)
		}
		if ev.ModelUsed != "" {
			model = ev.ModelUsed
		}
		if ev.Delta != "" {
			onDelta(ev.Delta)
		}
		if ev.Done {
			gotDone = true
			return model, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	if !gotDone {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%s", tr("The connection dropped before the full response arrived."))
	}
	return model, nil
}

func sourcePath(id string) string {
	return "/api/sources/" + url.PathEscape(id)
}

func (c *Client) toggleSource(id string, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	return c.post(sourcePath(id)+"/toggle", map[string]int{"enabled": v}, nil)
}

type SourceRunResult struct {
	Success      bool   `json:"success"`
	ItemsAdded   int    `json:"items_added"`
	ItemsUpdated int    `json:"items_updated"`
	ItemsSkipped int    `json:"items_skipped"`
	ItemsFailed  int    `json:"items_failed"`
	Status       string `json:"status"`
	Summary      string `json:"summary"`
}

func (c *Client) runSourceWithResult(id string) (SourceRunResult, error) {
	var out SourceRunResult
	err := c.postLong(sourcePath(id)+"/run", map[string]any{}, &out)
	return out, err
}

func (c *Client) runSource(id string) error {
	_, err := c.runSourceWithResult(id)
	return err
}

func (c *Client) deleteSource(id string) error {
	return c.del(sourcePath(id), nil)
}

func (c *Client) saveSource(form SourceForm, editing bool) error {
	if editing {
		return c.put(sourcePath(form.ID), form, nil)
	}
	return c.post("/api/sources", form, nil)
}

type SourcesImportResult struct {
	Success          bool     `json:"success"`
	SourcesCreated   int      `json:"sources_created"`
	SourcesUpdated   int      `json:"sources_updated"`
	PluginsInstalled int      `json:"plugins_installed"`
	PluginsSkipped   int      `json:"plugins_skipped"`
	Warnings         []string `json:"warnings"`
}

func (c *Client) sourcesExport() ([]byte, error) {
	raw, _, err := c.rawGet("/api/sources/export")
	return raw, err
}

func (c *Client) sourcesImport(raw []byte) (SourcesImportResult, error) {
	var out SourcesImportResult
	err := c.rawPost("/api/sources/import", raw, &out)
	return out, err
}

func (c *Client) saveAISettings(s AISettings) error {
	return c.post("/api/ai/settings", s, nil)
}

func (c *Client) testAI(profile ProviderProfile, systemPrompt string) (TestResult, error) {
	var r TestResult
	err := c.post("/api/ai/test", map[string]any{
		"profile":       profile,
		"system_prompt": systemPrompt,
	}, &r)
	return r, err
}

func (c *Client) discoverModels(provider, baseURL, apiKey, profileID string) ([]string, error) {
	var r DiscoverModelsResult
	err := c.post("/api/ai/models/discover", map[string]string{
		"provider":   provider,
		"base_url":   baseURL,
		"api_key":    apiKey,
		"profile_id": profileID,
	}, &r)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(r.Models))
	for _, model := range r.Models {
		if id := strings.TrimSpace(model.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// modelCatalog loads the models.dev snapshot the server caches. A refresh asks
// it to re-fetch from the network first, which can take a while, hence the
// long-lived HTTP client.
func (c *Client) modelCatalog(refresh bool) ([]CatalogProvider, error) {
	var r CatalogSnapshot
	path := "/api/ai/catalog"
	if refresh {
		path += "?refresh=1"
	}
	if err := c.doWith(c.hcLong, http.MethodGet, path, nil, &r); err != nil {
		return nil, err
	}
	return r.Providers, nil
}

func (c *Client) generateDaily(date, typ string) error {
	return c.post("/api/ai/daily/generate", map[string]string{
		"date": date, "report_type": typ,
	}, nil)
}

func (c *Client) startEvaluation() error {
	return c.post("/api/ai/start_eval", map[string]any{}, nil)
}

func (c *Client) browserAction(action, connID string) error {
	return c.post("/api/browsers/"+action, map[string]string{"conn_id": connID}, nil)
}

func (c *Client) saveDesktopSettings(external bool, token string, apiEnabled, mcpEnabled bool) (DesktopSettings, error) {
	var d DesktopSettings
	err := c.post("/api/desktop/settings", map[string]any{
		"external_enabled": external,
		"api_token":        token,
		"api_enabled":      apiEnabled,
		"mcp_enabled":      mcpEnabled,
	}, &d)
	return d, err
}

func (c *Client) installASR() (*ASREnv, error) {
	var result struct {
		Env *ASREnv `json:"env"`
	}
	client := *c.hcLong
	client.Timeout = 11 * time.Minute
	err := c.doWith(&client, http.MethodPost, "/api/asr/install", []byte("{}"), &result)
	return result.Env, err
}

func (c *Client) extract(url, adapter string) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.post("/api/extract", map[string]string{"url": url}, &out)
	return out, err
}

func (c *Client) platformCapture(adapter, value string) (json.RawMessage, error) {
	var out json.RawMessage
	var path string
	var body map[string]string
	switch adapter {
	case "twitter-search":
		path, body = "/api/twitter/search", map[string]string{"query": value}
	case "twitter-timeline":
		path, body = "/api/twitter/timeline", map[string]string{"kind": value}
	case "twitter-likes":
		path, body = "/api/twitter/likes", map[string]string{}
	case "reddit-subreddit":
		path, body = "/api/reddit/subreddit", map[string]string{"subreddit": value}
	case "reddit-search":
		path, body = "/api/reddit/search", map[string]string{"query": value}
	case "reddit-thread":
		path, body = "/api/reddit/thread", map[string]string{"url": value}
	case "xhs-search":
		path, body = "/api/xiaohongshu/search", map[string]string{"query": value}
	case "xhs-note":
		path, body = "/api/xiaohongshu/note", map[string]string{"url": value}
	case "gsc":
		path, body = "/api/gsc/record", map[string]string{"kind": value}
	default:
		return nil, fmt.Errorf("%s", tr("Unknown capture action: %s", adapter))
	}
	err := c.post(path, body, &out)
	return out, err
}

func (c *Client) configExport() ([]byte, error) {
	raw, _, err := c.rawGet("/api/config/export")
	return raw, err
}

func (c *Client) configImport(raw []byte) (map[string]any, error) {
	var out map[string]any
	err := c.rawPost("/api/config/import", raw, &out)
	return out, err
}

// --- curation & custom feeds ---

func (c *Client) listCustomFeeds() ([]CustomFeed, error) {
	var out []CustomFeed
	err := c.get("/api/custom-feeds", &out)
	return out, err
}

func (c *Client) saveCustomFeed(f CustomFeed) (CustomFeed, error) {
	var out CustomFeed
	err := c.post("/api/custom-feeds", f, &out)
	return out, err
}

func (c *Client) deleteCustomFeed(id string) error {
	return c.del("/api/custom-feeds/"+q(id), nil)
}

func (c *Client) listCurationRules() ([]CurationRule, error) {
	var out []CurationRule
	err := c.get("/api/curation/rules", &out)
	return out, err
}

func (c *Client) createCurationRule(r CurationRule) (CurationRule, error) {
	var out CurationRule
	err := c.post("/api/curation/rules", r, &out)
	return out, err
}

func (c *Client) deleteCurationRule(id int64) error {
	return c.del(fmt.Sprintf("/api/curation/rules/%d", id), nil)
}

func (c *Client) getInterestProfile() (UserInterestProfile, error) {
	var out UserInterestProfile
	err := c.get("/api/curation/profile", &out)
	return out, err
}

func (c *Client) saveInterestProfile(p UserInterestProfile) error {
	return c.put("/api/curation/profile", p, nil)
}

func (c *Client) submitFeedback(itemID int64, action, target string) error {
	return c.post(fmt.Sprintf("/api/items/%d/feedback", itemID), map[string]string{
		"action":       action,
		"target_value": target,
	}, nil)
}

func (c *Client) markReadBatch(filter Filter, since string) (int64, error) {
	ids, err := c.markReadBatchIDs(filter, since)
	return int64(len(ids)), err
}

// markReadBatchIDs marks the matching unread items as read and returns their
// IDs so the UI can offer an undo toast.
func (c *Client) markReadBatchIDs(filter Filter, since string) ([]int64, error) {
	var out struct {
		IDs []int64 `json:"ids"`
	}
	err := c.post("/api/items/mark-read-batch", struct {
		item.SubscriptionScope
		SourceID       string `json:"source_id"`
		SourceCategory string `json:"source_category"`
		Since          string `json:"since"`
		Read           bool   `json:"read"`
	}{filter.SubscriptionScope, filter.SourceID, filter.SourceCategory, since, true}, &out)
	return out.IDs, err
}

// setItemsReadStatus restores or changes read_status for explicit item IDs.
func (c *Client) setItemsReadStatus(ids []int64, read bool) error {
	return c.post("/api/items/mark-read-batch", struct {
		ItemIDs []int64 `json:"item_ids"`
		Read    bool    `json:"read"`
	}{ids, read}, nil)
}

func (c *Client) listUnhealthySources() ([]Source, error) {
	var out []Source
	err := c.get("/api/sources/unhealthy", &out)
	return out, err
}

// --- js data-source plugins ---

func (c *Client) listPlugins() (PluginListResponse, error) {
	var out PluginListResponse
	err := c.get("/api/plugins", &out)
	return out, err
}

func (c *Client) reloadPlugins() (PluginListResponse, error) {
	var out PluginListResponse
	err := c.post("/api/plugins/reload", nil, &out)
	return out, err
}

func (c *Client) installPlugin(fileName, code string, enabled bool) (PluginInfo, error) {
	var out PluginInfo
	err := c.post("/api/plugins", map[string]any{
		"file_name": fileName,
		"code":      code,
		"enabled":   enabled,
	}, &out)
	return out, err
}

func (c *Client) togglePlugin(pluginType string, enabled bool) (PluginInfo, error) {
	var out PluginInfo
	err := c.post("/api/plugins/"+q(pluginType)+"/toggle", map[string]bool{"enabled": enabled}, &out)
	return out, err
}

func (c *Client) deletePlugin(pluginType string) error {
	return c.del("/api/plugins/"+q(pluginType), nil)
}

func (c *Client) dryRunPlugin(pluginType, configJSON, sampleURL string) (PluginDryRunResult, error) {
	var out PluginDryRunResult
	err := c.post("/api/plugins/"+q(pluginType)+"/dry-run", map[string]string{
		"config": configJSON,
		"url":    sampleURL,
	}, &out)
	return out, err
}

func (c *Client) savePluginSecrets(pluginType string, secrets map[string]string) (map[string]PluginSecretStatus, error) {
	var resp struct {
		Secrets map[string]PluginSecretStatus `json:"secrets"`
	}
	err := c.post("/api/plugins/"+q(pluginType)+"/secrets", map[string]any{"secrets": secrets}, &resp)
	return resp.Secrets, err
}
