package config

import (
	"testing"
	"time"
)

func TestDesktopSettingsCapabilityDefaults(t *testing.T) {
	var zero DesktopSettings
	if !zero.ServeAPI() || !zero.ServeMCP() {
		t.Fatalf("zero settings should default both capabilities on: api=%v mcp=%v", zero.ServeAPI(), zero.ServeMCP())
	}
	off := false
	on := true
	explicit := DesktopSettings{APIEnabled: &off, MCPEnabled: &on}
	if explicit.ServeAPI() || !explicit.ServeMCP() {
		t.Fatalf("explicit settings not honored: api=%v mcp=%v", explicit.ServeAPI(), explicit.ServeMCP())
	}
}

func TestSettingsCapabilityDefaultsAndUpdates(t *testing.T) {
	var zero Settings
	if !zero.ServeAPI() || !zero.ServeMCP() {
		t.Fatal("zero Settings should default both capabilities on")
	}
	zero.SetServeAPI(false)
	zero.SetServeMCP(false)
	if zero.ServeAPI() || zero.ServeMCP() {
		t.Fatal("capability updates were not applied")
	}
	if zero.ValidInternalToken("") {
		t.Fatal("empty token must never validate")
	}
	zero.SetInternalToken("abc")
	if !zero.ValidInternalToken("abc") || zero.ValidInternalToken("abd") {
		t.Fatal("internal token validation mismatch")
	}
}

func TestWebsocketTimeoutDefaultsClampingAndRoundTrip(t *testing.T) {
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", t.TempDir())

	loaded := LoadDesktopSettings()
	if got := loaded.WebsocketTimeout(); got != DefaultWebsocketTimeoutSeconds {
		t.Fatalf("expected default %d, got %d", DefaultWebsocketTimeoutSeconds, got)
	}
	if got := ClampWebsocketTimeoutSeconds(1); got != MinWebsocketTimeoutSeconds {
		t.Fatalf("expected min clamp %d, got %d", MinWebsocketTimeoutSeconds, got)
	}
	if got := ClampWebsocketTimeoutSeconds(999); got != MaxWebsocketTimeoutSeconds {
		t.Fatalf("expected max clamp %d, got %d", MaxWebsocketTimeoutSeconds, got)
	}

	if _, err := UpdateDesktopSettings(func(s *DesktopSettings) error {
		s.WebsocketTimeoutSeconds = 90
		return nil
	}); err != nil {
		t.Fatalf("UpdateDesktopSettings failed: %v", err)
	}
	reloaded := LoadDesktopSettings()
	if got := reloaded.WebsocketTimeout(); got != 90 {
		t.Fatalf("expected persisted 90, got %d", got)
	}

	var runtimeSettings Settings
	if got := runtimeSettings.WebsocketTimeoutDuration(); got != 30*time.Second {
		t.Fatalf("expected zero runtime timeout 30s, got %v", got)
	}
	runtimeSettings.SetWebsocketTimeoutSeconds(120)
	if got := runtimeSettings.WebsocketTimeoutDuration(); got != 120*time.Second {
		t.Fatalf("expected updated runtime timeout 120s, got %v", got)
	}
}
