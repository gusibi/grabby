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

func TestRetentionDaysDefaultsClampingAndRoundTrip(t *testing.T) {
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", t.TempDir())
	t.Setenv("DATA_RETENTION_DAYS", "")

	loaded := LoadDesktopSettings()
	if got := loaded.RetentionDaysValue(); got != DefaultRetentionDays {
		t.Fatalf("expected default %d, got %d", DefaultRetentionDays, got)
	}
	if got := ClampRetentionDays(0); got != DefaultRetentionDays {
		t.Fatalf("expected zero to default %d, got %d", DefaultRetentionDays, got)
	}
	if got := ClampRetentionDays(-5); got != DefaultRetentionDays {
		t.Fatalf("expected negative to default %d, got %d", DefaultRetentionDays, got)
	}
	if got := ClampRetentionDays(1); got != MinRetentionDays {
		t.Fatalf("expected min %d, got %d", MinRetentionDays, got)
	}
	if got := ClampRetentionDays(99999); got != MaxRetentionDays {
		t.Fatalf("expected max %d, got %d", MaxRetentionDays, got)
	}

	if _, err := UpdateDesktopSettings(func(s *DesktopSettings) error {
		s.RetentionDays = 50
		return nil
	}); err != nil {
		t.Fatalf("UpdateDesktopSettings failed: %v", err)
	}
	if got := LoadDesktopSettings().RetentionDaysValue(); got != 50 {
		t.Fatalf("expected persisted 50, got %d", got)
	}
	if got := RetentionDays(); got != 50 {
		t.Fatalf("expected RetentionDays 50, got %d", got)
	}
	t.Setenv("DATA_RETENTION_DAYS", "10")
	if got := RetentionDays(); got != 50 {
		t.Fatalf("desktop setting should win over env, got %d", got)
	}

	// A headless install with no desktop settings file falls back to the env.
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", t.TempDir())
	if got := RetentionDays(); got != 10 {
		t.Fatalf("expected DATA_RETENTION_DAYS fallback 10, got %d", got)
	}
}

func TestFxEmbedSettingsDefaultsAndPersistence(t *testing.T) {
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", t.TempDir())
	t.Setenv(FxEmbedAPIBaseEnv, "")

	if cfg := FxEmbedSettings(); cfg.Enabled {
		t.Fatalf("FxEmbed should be opt-in and disabled by default: %+v", cfg)
	}
	if got := NormalizeFxEmbedAPIBase("  "); got != DefaultFxEmbedAPIBase {
		t.Fatalf("empty base normalized to %q, want %q", got, DefaultFxEmbedAPIBase)
	}
	if got := NormalizeFxEmbedAPIBase(" https://fx.example.com/// "); got != "https://fx.example.com" {
		t.Fatalf("normalized base = %q", got)
	}

	if _, err := UpdateDesktopSettings(func(s *DesktopSettings) error {
		s.FxEmbedEnabled = true
		s.FxEmbedAPIBase = "https://fx.example.com/"
		return nil
	}); err != nil {
		t.Fatalf("UpdateDesktopSettings failed: %v", err)
	}
	cfg := FxEmbedSettings()
	if !cfg.Enabled || cfg.APIBase != "https://fx.example.com" {
		t.Fatalf("persisted FxEmbed settings = %+v", cfg)
	}

	// An env override enables FxEmbed and wins over the desktop setting.
	t.Setenv(FxEmbedAPIBaseEnv, "https://self-hosted.example.com")
	cfg = FxEmbedSettings()
	if !cfg.Enabled || cfg.APIBase != "https://self-hosted.example.com" {
		t.Fatalf("env FxEmbed settings = %+v", cfg)
	}
}
