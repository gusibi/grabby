package httpiface

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"go-server/internal/config"
)

func TestCapabilityGate(t *testing.T) {
	newServer := func(s *config.Settings) *echo.Echo {
		e := echo.New()
		e.Use(capabilityGate(s))
		ok := func(c echo.Context) error { return c.String(http.StatusOK, "ok") }
		for _, path := range []string{"/mcp", "/mcp/sse", "/api/extract", "/open/api/items", "/api/browsers/register", "/ws_browser", "/api/workspaces/1/drafts/2/cards", "/api/workspaces/1/edit"} {
			e.Any(path, ok)
		}
		return e
	}
	request := func(e *echo.Echo, path, internalToken string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if internalToken != "" {
			req.Header.Set(config.InternalTokenHeader, internalToken)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}

	t.Run("both enabled by default", func(t *testing.T) {
		e := newServer(&config.Settings{})
		if got := request(e, "/api/extract", ""); got != http.StatusOK {
			t.Fatalf("api status = %d", got)
		}
		if got := request(e, "/mcp", ""); got != http.StatusOK {
			t.Fatalf("mcp status = %d", got)
		}
	})

	t.Run("mcp only", func(t *testing.T) {
		s := &config.Settings{}
		s.SetServeAPI(false)
		s.SetInternalToken("ui-token")
		e := newServer(s)

		for _, path := range []string{"/api/extract", "/open/api/items"} {
			if got := request(e, path, ""); got != http.StatusNotFound {
				t.Fatalf("%s without internal token = %d, want 404", path, got)
			}
		}
		if got := request(e, "/api/extract", "wrong"); got != http.StatusNotFound {
			t.Fatalf("api with wrong internal token = %d, want 404", got)
		}
		if got := request(e, "/api/extract", "ui-token"); got != http.StatusOK {
			t.Fatalf("api with internal token = %d, want 200", got)
		}
		// The browser extension handshake stays available in both modes.
		if got := request(e, "/api/browsers/register", ""); got != http.StatusOK {
			t.Fatalf("register = %d, want 200", got)
		}
		if got := request(e, "/ws_browser", ""); got != http.StatusOK {
			t.Fatalf("ws_browser = %d, want 200", got)
		}
		// MCP does not depend on the internal UI token or the API switch.
		if got := request(e, "/mcp", ""); got != http.StatusOK {
			t.Fatalf("mcp = %d, want 200", got)
		}
		if got := request(e, "/mcp/sse", ""); got != http.StatusOK {
			t.Fatalf("mcp/sse = %d, want 200", got)
		}
	})

	t.Run("desktop loopback card studio document", func(t *testing.T) {
		s := &config.Settings{DesktopMode: true}
		s.SetServeAPI(false)
		s.SetInternalToken("ui-token")
		e := newServer(s)

		local := func(path, internalToken string) int {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = "127.0.0.1:45678"
			if internalToken != "" {
				req.Header.Set(config.InternalTokenHeader, internalToken)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			return rec.Code
		}
		if got := local("/api/workspaces/1/drafts/2/cards", ""); got != http.StatusOK {
			t.Fatalf("card studio document without header = %d, want 200", got)
		}
		if got := local("/api/workspaces/1/edit", ""); got != http.StatusNotFound {
			t.Fatalf("other API without header = %d, want 404", got)
		}
		if got := local("/api/workspaces/1/edit", "ui-token"); got != http.StatusOK {
			t.Fatalf("other API with internal header = %d, want 200", got)
		}
	})

	t.Run("api only", func(t *testing.T) {
		s := &config.Settings{}
		s.SetServeMCP(false)
		e := newServer(s)
		for _, path := range []string{"/mcp", "/mcp/sse"} {
			if got := request(e, path, ""); got != http.StatusNotFound {
				t.Fatalf("%s = %d, want 404", path, got)
			}
		}
		if got := request(e, "/api/extract", ""); got != http.StatusOK {
			t.Fatalf("api = %d, want 200", got)
		}
	})
}

func TestDesktopSettingsTogglesCapabilitiesLive(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", dir)

	settings := &config.Settings{DesktopMode: true}
	e := echo.New()
	api := e.Group("/api")
	registerDesktopSettings(api, Dependencies{Settings: settings}, newAdminAuth(settings))

	post := func(body string) (int, map[string]any) {
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	// Default snapshot advertises both capabilities on.
	getReq := httptest.NewRequest(http.MethodGet, "/api/desktop/settings", nil)
	getRec := httptest.NewRecorder()
	e.ServeHTTP(getRec, getReq)
	var snap map[string]any
	if err := json.Unmarshal(getRec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap["api_enabled"] != true || snap["mcp_enabled"] != true {
		t.Fatalf("default snapshot = %v", snap)
	}

	// MCP only takes effect without a restart.
	code, body := post(`{"api_enabled":false,"mcp_enabled":true}`)
	if code != http.StatusOK {
		t.Fatalf("save mcp-only status = %d body=%v", code, body)
	}
	if settings.ServeAPI() || !settings.ServeMCP() {
		t.Fatalf("after save: api=%v mcp=%v", settings.ServeAPI(), settings.ServeMCP())
	}
	if body["api_enabled"] != false || body["mcp_enabled"] != true {
		t.Fatalf("response snapshot = %v", body)
	}

	// Turning both off is rejected and leaves the previous state intact.
	code, _ = post(`{"api_enabled":false,"mcp_enabled":false}`)
	if code != http.StatusBadRequest {
		t.Fatalf("both-off status = %d, want 400", code)
	}
	if settings.ServeAPI() || !settings.ServeMCP() {
		t.Fatalf("rejected save changed settings: api=%v mcp=%v", settings.ServeAPI(), settings.ServeMCP())
	}
}

func TestDesktopSettingsRetentionDays(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", dir)
	t.Setenv("DATA_RETENTION_DAYS", "")

	settings := &config.Settings{DesktopMode: true}
	e := echo.New()
	api := e.Group("/api")
	registerDesktopSettings(api, Dependencies{Settings: settings}, newAdminAuth(settings))

	get := func() map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/settings", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("get status = %d", rec.Code)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := get()["retention_days"]; got != float64(config.DefaultRetentionDays) {
		t.Fatalf("default retention_days = %v", got)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/desktop/settings", strings.NewReader(`{"retention_days":50}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("post status = %d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["retention_days"] != float64(50) {
		t.Fatalf("response retention_days = %v", out["retention_days"])
	}
	if got := config.LoadDesktopSettings().RetentionDays; got != 50 {
		t.Fatalf("persisted retention_days = %d", got)
	}
}

func TestDesktopSettingsFxEmbed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", dir)
	t.Setenv("FXEMBED_API_BASE", "")

	settings := &config.Settings{DesktopMode: true}
	e := echo.New()
	api := e.Group("/api")
	registerDesktopSettings(api, Dependencies{Settings: settings}, newAdminAuth(settings))

	get := func() map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/settings", nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("get status = %d", rec.Code)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	post := func(body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	snap := get()
	if snap["fxembed_enabled"] != false || snap["fxembed_api_base"] != config.DefaultFxEmbedAPIBase {
		t.Fatalf("default fxembed snapshot = %v / %v", snap["fxembed_enabled"], snap["fxembed_api_base"])
	}

	code, _ := post(`{"fxembed_enabled":true,"fxembed_api_base":"not-a-url"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid base status = %d, want 400", code)
	}
	if cfg := config.FxEmbedSettings(); cfg.Enabled {
		t.Fatalf("rejected update changed settings: %+v", cfg)
	}

	code, out := post(`{"fxembed_enabled":true,"fxembed_api_base":"https://fx.example.com/"}`)
	if code != http.StatusOK {
		t.Fatalf("save fxembed status = %d body=%v", code, out)
	}
	if out["fxembed_enabled"] != true || out["fxembed_api_base"] != "https://fx.example.com" {
		t.Fatalf("response snapshot = %v", out)
	}
	if cfg := config.FxEmbedSettings(); !cfg.Enabled || cfg.APIBase != "https://fx.example.com" {
		t.Fatalf("persisted fxembed = %+v", cfg)
	}
}
