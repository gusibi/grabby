package httpiface

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"go-server/internal/application/backup"
	"go-server/internal/domain/source"
	"go-server/internal/infrastructure/sqlite"
	"go-server/internal/plugin"
)

func newConfigTestDB(t *testing.T) *sqlite.Database {
	t.Helper()
	db, err := sqlite.NewDatabase(":memory:")
	if err != nil {
		t.Fatalf("NewDatabase: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestExportConfigReturnsDownloadableDocument(t *testing.T) {
	db := newConfigTestDB(t)
	if err := db.InsertSource(sqlite.Source{
		ID: "exported", Name: "Exported", Type: "rss", URL: "https://exported.example/feed",
		Schedule: "0 */2 * * *", Enabled: 1, DefaultCategory: "auto", Config: "{}", Category: "Tech",
	}); err != nil {
		t.Fatalf("InsertSource: %v", err)
	}

	h := &configHandlers{deps: Dependencies{DB: db, Logger: zap.NewNop()}}
	req := httptest.NewRequest(http.MethodGet, "/api/config/export", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)

	if err := h.exportConfig(c); err != nil {
		t.Fatalf("exportConfig: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if disposition := rec.Header().Get("Content-Disposition"); !strings.Contains(disposition, "grabby-config-") {
		t.Fatalf("missing attachment filename: %q", disposition)
	}

	var doc backup.Document
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if doc.App != backup.AppName || doc.Version != backup.Version || doc.AI == nil {
		t.Fatalf("unexpected document header: %+v", doc)
	}
	found := false
	for _, src := range doc.Sources {
		if src.ID == "exported" {
			found = true
			if src.Category != "Tech" || src.URL != "https://exported.example/feed" {
				t.Fatalf("source was not exported faithfully: %+v", src)
			}
		}
	}
	if !found {
		t.Fatalf("exported document is missing the source: %+v", doc.Sources)
	}
}

func TestImportConfigAcceptsDirectDocument(t *testing.T) {
	db := newConfigTestDB(t)
	h := &configHandlers{deps: Dependencies{DB: db, Logger: zap.NewNop()}}

	body := `{
		"version": 1,
		"app": "grabby",
		"sources": [
			{"id": "restored", "name": "Restored", "type": "rss", "url": "https://restored.example/feed", "schedule": "0 * * * *", "enabled": 1, "default_category": "auto", "config": "{}", "category": "AI"}
		]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/config/import", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)

	if err := h.importConfig(c); err != nil {
		t.Fatalf("importConfig: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var res struct {
		Success        bool `json:"success"`
		SourcesCreated int  `json:"sources_created"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !res.Success || res.SourcesCreated != 1 {
		t.Fatalf("unexpected response: %+v", res)
	}
	src, err := db.GetSource("restored")
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if src == nil || src.Name != "Restored" || src.Category != "AI" {
		t.Fatalf("source was not imported: %+v", src)
	}
}

func TestImportConfigRejectsInvalidBody(t *testing.T) {
	db := newConfigTestDB(t)
	h := &configHandlers{deps: Dependencies{DB: db, Logger: zap.NewNop()}}

	req := httptest.NewRequest(http.MethodPost, "/api/config/import", strings.NewReader(`{"version":1,"sources":[]}`))
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)

	if err := h.importConfig(c); err != nil {
		t.Fatalf("importConfig: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

const testPluginCode = `export const manifest = {
  type: "demo_plugin",
  name: "Demo Plugin",
  url_required: false
};
export function fetch(ctx) {
  return { items: [] };
}`

func TestExportSourcesIncludesPluginAndOmitsAI(t *testing.T) {
	db := newConfigTestDB(t)
	if err := db.InsertSource(sqlite.Source{
		ID: "monid", Name: "Monid", Type: "demo_plugin", URL: "",
		Schedule: "0 */2 * * *", Enabled: 1, DefaultCategory: "auto", Config: `{"query":"ai"}`, Category: "AI",
	}); err != nil {
		t.Fatalf("InsertSource: %v", err)
	}
	mgr := plugin.NewManager(t.TempDir(), plugin.HostDeps{}, nil)
	if _, err := mgr.Install("demo_plugin.js", testPluginCode, true); err != nil {
		t.Fatalf("Install: %v", err)
	}
	h := &configHandlers{deps: Dependencies{DB: db, PluginManager: mgr, Logger: zap.NewNop()}}

	req := httptest.NewRequest(http.MethodGet, "/api/sources/export", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	if err := h.exportSources(c); err != nil {
		t.Fatalf("exportSources: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if disposition := rec.Header().Get("Content-Disposition"); !strings.Contains(disposition, "grabby-sources-") {
		t.Fatalf("missing attachment filename: %q", disposition)
	}
	var doc backup.Document
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if doc.AI != nil {
		t.Fatalf("sources export must omit AI settings: %+v", doc.AI)
	}
	var exported *backup.SourceConfig
	for i := range doc.Sources {
		if doc.Sources[i].ID == "monid" {
			exported = &doc.Sources[i]
			break
		}
	}
	if exported == nil || exported.URL != "" || exported.Type != "demo_plugin" {
		t.Fatalf("source not exported faithfully: %+v", doc.Sources)
	}
	if len(doc.Plugins) != 1 || doc.Plugins[0].Type != "demo_plugin" || doc.Plugins[0].Code != testPluginCode {
		t.Fatalf("plugin code not bundled: %+v", doc.Plugins)
	}
}

func TestImportSourcesInstallsMissingPluginAndUpsertsSources(t *testing.T) {
	db := newConfigTestDB(t)
	mgr := plugin.NewManager(t.TempDir(), plugin.HostDeps{}, nil)
	if err := db.InsertSource(sqlite.Source{
		ID: "keep", Name: "Keep", Type: "rss", URL: "https://keep.example/feed",
		Schedule: "0 * * * *", Enabled: 1, DefaultCategory: "auto", Config: "{}", Category: "General",
	}); err != nil {
		t.Fatalf("InsertSource: %v", err)
	}

	doc := backup.BuildSources(
		[]source.Source{{
			ID: "monid", Name: "Monid", Type: "demo_plugin", URL: "",
			Schedule: "0 */2 * * *", Enabled: 1, DefaultCategory: "auto", Config: `{"query":"ai"}`, Category: "AI",
		}},
		[]backup.PluginConfig{{Type: "demo_plugin", FileName: "demo_plugin.js", Enabled: true, Code: testPluginCode}},
	)
	raw, err := backup.Encode(doc)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	h := &configHandlers{deps: Dependencies{DB: db, PluginManager: mgr, Logger: zap.NewNop()}}
	importDoc := func() map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/sources/import", strings.NewReader(string(raw)))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := echo.New().NewContext(req, rec)
		if err := h.importSources(c); err != nil {
			t.Fatalf("importSources: %v", err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return out
	}

	first := importDoc()
	if first["sources_created"] != float64(1) || first["plugins_installed"] != float64(1) {
		t.Fatalf("unexpected first import response: %+v", first)
	}
	src, err := db.GetSource("monid")
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if src == nil || src.Type != "demo_plugin" || src.URL != "" || src.Config != `{"query":"ai"}` {
		t.Fatalf("source was not imported: %+v", src)
	}
	code, info, err := mgr.GetCode("demo_plugin")
	if err != nil || info == nil || code != testPluginCode || !info.Enabled {
		t.Fatalf("plugin was not installed: info=%+v err=%v", info, err)
	}
	keep, _ := db.GetSource("keep")
	if keep == nil || keep.Name != "Keep" {
		t.Fatalf("unrelated source was modified: %+v", keep)
	}

	second := importDoc()
	if second["sources_updated"] != float64(1) || second["plugins_installed"] != float64(0) || second["plugins_skipped"] != float64(1) {
		t.Fatalf("unexpected second import response: %+v", second)
	}
}

func TestImportSourcesDoesNotOverwriteExistingPlugin(t *testing.T) {
	db := newConfigTestDB(t)
	mgr := plugin.NewManager(t.TempDir(), plugin.HostDeps{}, nil)
	localCode := strings.Replace(testPluginCode, "Demo Plugin", "Local Plugin", 1)
	if _, err := mgr.Install("demo_plugin.js", localCode, true); err != nil {
		t.Fatalf("Install: %v", err)
	}
	doc := backup.BuildSources(
		[]source.Source{{
			ID: "monid", Name: "Monid", Type: "demo_plugin", URL: "",
			Schedule: "0 */2 * * *", Enabled: 1, DefaultCategory: "auto", Config: "{}", Category: "AI",
		}},
		[]backup.PluginConfig{{Type: "demo_plugin", FileName: "demo_plugin.js", Enabled: true, Code: testPluginCode}},
	)
	raw, _ := backup.Encode(doc)
	h := &configHandlers{deps: Dependencies{DB: db, PluginManager: mgr, Logger: zap.NewNop()}}
	req := httptest.NewRequest(http.MethodPost, "/api/sources/import", strings.NewReader(string(raw)))
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	if err := h.importSources(c); err != nil {
		t.Fatalf("importSources: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var res struct {
		PluginsInstalled int      `json:"plugins_installed"`
		PluginsSkipped   int      `json:"plugins_skipped"`
		Warnings         []string `json:"warnings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if res.PluginsInstalled != 0 || res.PluginsSkipped != 1 || len(res.Warnings) == 0 {
		t.Fatalf("expected an existing plugin to be kept with a warning: %+v", res)
	}
	code, _, _ := mgr.GetCode("demo_plugin")
	if code != localCode {
		t.Fatalf("existing plugin was overwritten: %s", code)
	}
}
