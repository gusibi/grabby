package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-server/internal/application/transcribe"
	"go-server/internal/application/tts"
	domainai "go-server/internal/domain/ai"
	"go-server/internal/domain/capture"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

type mockStore struct {
	items    map[string]*item.ScrapedItem
	settings map[string]string
}

func (m *mockStore) GetScrapedItemFullByURL(u string) (*item.ScrapedItem, error) {
	return m.items[u], nil
}
func (m *mockStore) GetSetting(k, def string) (string, error) {
	if v, ok := m.settings[k]; ok {
		return v, nil
	}
	return def, nil
}
func (m *mockStore) SaveSetting(k, v string) error {
	m.settings[k] = v
	return nil
}

type mockBrowser struct {
	lastCmd string
	resp    *capture.BrowserResponse
}

func (m *mockBrowser) ResolveBrowserConnID(_ string) (string, error) { return "conn-1", nil }
func (m *mockBrowser) SendMessage(_ context.Context, req *capture.BrowserRequest, _ string) (*capture.BrowserResponse, error) {
	m.lastCmd = req.Command
	return m.resp, nil
}
func (m *mockBrowser) GetBrowserList() []map[string]any { return []map[string]any{{"name": "chrome"}} }

type mockAI struct{}

func (m *mockAI) CompleteForPlugin(_ context.Context, prompt string, _ *json.RawMessage) (string, string, error) {
	if strings.Contains(prompt, "JSON") {
		return `{"tag":"extracted","score":9}`, "mock-model", nil
	}
	return "AI summary for: " + prompt, "mock-model", nil
}
func (m *mockAI) Settings() domainai.AISettings { return domainai.AISettings{} }

type mockASR struct{}

func (m *mockASR) TranscribeMedia(_ context.Context, mediaURL string, _ bool) (string, error) {
	return "Transcript of " + mediaURL, nil
}
func (m *mockASR) CheckEnvironment() transcribe.EnvStatus {
	return transcribe.EnvStatus{CloudReady: true}
}

type mockTTS struct{}

func (m *mockTTS) Synthesize(_ context.Context, _ domainai.AISettings, text string) (*tts.Result, error) {
	return &tts.Result{Audio: []byte("fake-mp3-" + text), DurationSeconds: 12, Provider: "mock", Voice: "test"}, nil
}

type mockRegistrar struct {
	reg *ingestion.Registry
}

func (r *mockRegistrar) RegisterProvider(p ingestion.Provider) error {
	return r.reg.RegisterProvider(p)
}
func (r *mockRegistrar) UnregisterProvider(t string) { r.reg.Unregister(t) }

func TestExecutePluginFullHostSDK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html><body><div class="post"><a href="https://example.com/p1">Hello JS Plugin</a></div></body></html>`))
	}))
	defer srv.Close()

	code := `
export const manifest = {
  type: "sdk_demo",
  name: "SDK Demo",
  version: "1.0.0",
  permissions: ["domain:*", "browser:extract", "ai", "asr", "tts"],
  config_schema: [{ key: "endpoint", label: "Endpoint", type: "string" }]
};

export function fetch(ctx) {
  const res = grabby.http.get(ctx.config.endpoint);
  const doc = grabby.parse.html(res.body);
  const link = doc.select(".post a")[0];
  const extracted = grabby.browser.extract(link.attr("href"));
  const aiOut = grabby.ai.complete("Summarize");
  const jsonOut = grabby.ai.extractJSON("Return JSON");
  const transcript = grabby.asr.transcribe("https://cdn.example.com/ep1.mp3");
  const audio = grabby.tts.synthesize("Hello listener");

  grabby.store.set("cursor", "v2");
  grabby.log.info("cursor=" + grabby.store.get("cursor"));

  return {
    items: [{
      title: link.text(),
      url: link.attr("href"),
      content: extracted.markdown + "\n" + aiOut.text + "\n" + transcript.text,
      metadata: { audio_url: audio.audio_url, tag: jsonOut.tag }
    }]
  };
}
`
	m, err := ParseManifest(code)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}

	store := &mockStore{items: map[string]*item.ScrapedItem{}, settings: map[string]string{}}
	browser := &mockBrowser{
		resp: &capture.BrowserResponse{
			Success: true,
			Result:  capture.PageResult{Content: capture.PageContent{Markdown: "Browser body"}},
		},
	}
	deps := HostDeps{
		Store:      store,
		Browser:    browser,
		AI:         &mockAI{},
		ASR:        &mockASR{},
		TTS:        &mockTTS{},
		HTTPClient: srv.Client(),
		AudioDir:   t.TempDir(),
	}

	src := source.Source{
		ID:     "src-demo",
		Name:   "Demo",
		Type:   "sdk_demo",
		Config: `{"endpoint":"` + srv.URL + `"}`,
	}

	res, logs, err := ExecutePlugin(context.Background(), code, m, src, deps)
	if err != nil {
		t.Fatalf("ExecutePlugin: %v", err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(res.Items))
	}
	it := res.Items[0]
	if it.Title != "Hello JS Plugin" || !strings.Contains(it.Content, "Browser body") || !strings.Contains(it.Content, "Transcript of") {
		t.Fatalf("unexpected item: %+v", it)
	}
	if !strings.Contains(it.Metadata, "/open/api/plugins/audio/") {
		t.Fatalf("expected managed audio_url in metadata, got %s", it.Metadata)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "cursor=v2") {
		t.Fatalf("expected store cursor log, got %v", logs)
	}
}

func TestPermissionEnforcementAndManagerLifecycle(t *testing.T) {
	store := &mockStore{items: map[string]*item.ScrapedItem{}, settings: map[string]string{}}
	reg := ingestion.NewRegistry()
	mgr := NewManager(t.TempDir(), HostDeps{Store: store, AI: &mockAI{}}, &mockRegistrar{reg: reg})

	// Plugin without 'ai' permission should fail when calling grabby.ai.complete
	restrictedCode := `
export const manifest = {
  type: "restricted_demo",
  name: "Restricted",
  permissions: []
};
export function fetch(ctx) {
  grabby.ai.complete("secret");
  return { items: [] };
}
`
	info, err := mgr.Install("restricted_demo.js", restrictedCode, true)
	if err != nil || !info.Enabled {
		t.Fatalf("Install: %v, info=%+v", err, info)
	}
	if !reg.Has("restricted_demo") {
		t.Fatalf("expected plugin to be registered in ingestion.Registry")
	}

	dry := mgr.DryRun(context.Background(), "restricted_demo", "{}", "")
	if dry.Error == "" || !strings.Contains(dry.Error, "permission denied") {
		t.Fatalf("expected permission denied error, got %+v", dry)
	}

	// Disabling should unregister from ingestion.Registry
	if _, err := mgr.SetEnabled("restricted_demo", false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	if reg.Has("restricted_demo") {
		t.Fatalf("expected disabled plugin to be unregistered from Registry")
	}

	// Deleting should remove plugin cleanly
	if err := mgr.Delete("restricted_demo"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(mgr.List()) != 0 {
		t.Fatalf("expected empty plugin list after delete")
	}
}

func TestDemoGitHubIssuesPluginManifest(t *testing.T) {
	p := filepath.Join("..", "..", "..", "plugins", "github_issues.js")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read demo plugin: %v", err)
	}
	m, err := ParseManifest(string(raw))
	if err != nil {
		t.Fatalf("ParseManifest(github_issues.js): %v", err)
	}
	if m.Type != "github_issues" || m.Name != "GitHub Issues" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if len(m.ConfigSchema) == 0 || len(m.Permissions) == 0 {
		t.Fatalf("expected config_schema and permissions in demo manifest: %+v", m)
	}
}

func TestPluginItemActionsAndOptionalPublishTime(t *testing.T) {
	code := `
export const manifest = { type: "actions_demo", name: "Actions Demo" };
export function fetch(ctx) {
  return {
    items: [
      { url: "https://example.com/a", title: "Full", content: "body", metadata: { likes: 1 } },
      { url: "https://example.com/a", action: "update", metadata: { likes: 2 } },
      { url: "https://example.com/a", action: "delete" }
    ]
  };
}
`
	m, err := ParseManifest(code)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	res, _, err := ExecutePlugin(context.Background(), code, m, source.Source{ID: "s"}, HostDeps{Store: &mockStore{items: map[string]*item.ScrapedItem{}, settings: map[string]string{}}})
	if err != nil {
		t.Fatalf("ExecutePlugin: %v", err)
	}
	if len(res.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(res.Items))
	}
	if res.Items[0].Action != "upsert" || res.Items[0].PublishedAt != nil {
		t.Fatalf("default item: %+v", res.Items[0])
	}
	if res.Items[1].Action != "update" || res.Items[1].Title != "" || res.Items[1].Content != "" || res.Items[1].Metadata != `{"likes":2}` {
		t.Fatalf("update item: %+v", res.Items[1])
	}
	if res.Items[2].Action != "delete" {
		t.Fatalf("delete item: %+v", res.Items[2])
	}
}
