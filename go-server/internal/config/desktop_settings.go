package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	// DefaultWebsocketTimeoutSeconds is the desktop app's default timeout for
	// waiting on browser-extension WebSocket responses (e.g. MCP intercept/extract).
	DefaultWebsocketTimeoutSeconds = 30
	MinWebsocketTimeoutSeconds     = 5
	MaxWebsocketTimeoutSeconds     = 300

	// DefaultRetentionDays is how long collected items and operational history
	// are kept before the daily cleanup removes them.
	DefaultRetentionDays = 30
	MinRetentionDays     = 1
	MaxRetentionDays     = 3650

	// DefaultFxEmbedAPIBase is the public, free FxEmbed/FxTwitter API host.
	DefaultFxEmbedAPIBase = "https://api.fxtwitter.com"
	// FxEmbedAPIBaseEnv overrides the desktop setting and enables FxEmbed.
	FxEmbedAPIBaseEnv = "FXEMBED_API_BASE"
)

// ClampWebsocketTimeoutSeconds constrains a user-provided timeout to [5, 300].
// Non-positive values map to DefaultWebsocketTimeoutSeconds.
func ClampWebsocketTimeoutSeconds(seconds int) int {
	if seconds <= 0 {
		return DefaultWebsocketTimeoutSeconds
	}
	if seconds < MinWebsocketTimeoutSeconds {
		return MinWebsocketTimeoutSeconds
	}
	if seconds > MaxWebsocketTimeoutSeconds {
		return MaxWebsocketTimeoutSeconds
	}
	return seconds
}

// ClampRetentionDays constrains a user-provided retention window to
// [MinRetentionDays, MaxRetentionDays]. Non-positive values map to the default.
func ClampRetentionDays(days int) int {
	if days <= 0 {
		return DefaultRetentionDays
	}
	if days < MinRetentionDays {
		return MinRetentionDays
	}
	if days > MaxRetentionDays {
		return MaxRetentionDays
	}
	return days
}

// RetentionDays returns the effective retention window in days. An explicit
// desktop setting wins (matching the UI); DATA_RETENTION_DAYS is the fallback
// for headless installs without desktop-settings.json.
func RetentionDays() int {
	if s := LoadDesktopSettings(); s.RetentionDays > 0 {
		return ClampRetentionDays(s.RetentionDays)
	}
	if raw := strings.TrimSpace(os.Getenv("DATA_RETENTION_DAYS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			return ClampRetentionDays(n)
		}
	}
	return DefaultRetentionDays
}

// DesktopSettings holds preferences owned by the desktop app rather than the
// shared .env file. It lives in the per-user data directory, next to grabby.db,
// so the desktop build can default to "no token" without changing how the
// headless server or the web frontend read their credentials.
type DesktopSettings struct {
	Version         int    `json:"version"`
	ExternalEnabled bool   `json:"external_enabled"`
	APIToken        string `json:"api_token"`
	// OnboardingDone records that the first-run guide was finished or
	// skipped, so it does not greet every launch.
	OnboardingDone bool `json:"onboarding_done"`
	// AIConsent records that the user agreed to send captured content to
	// the third-party model providers they configure. It gates saving an
	// enabled AI configuration from the desktop UI.
	AIConsent bool `json:"ai_consent"`
	// Language overrides the interface language: "auto" follows the system,
	// "zh" or "en" pins it. An empty value means "auto".
	Language                   string   `json:"language"`
	ExpandedSubscriptionGroups []string `json:"expanded_subscription_groups,omitempty"`
	// APIEnabled and MCPEnabled toggle the two independent server
	// capabilities. Omitted values default to enabled, so older settings
	// files keep working.
	APIEnabled *bool `json:"api_enabled,omitempty"`
	MCPEnabled *bool `json:"mcp_enabled,omitempty"`
	// WebsocketTimeoutSeconds sets the default timeout (in seconds) for waiting
	// on browser-extension responses. Omitted or <= 0 defaults to 30 seconds.
	WebsocketTimeoutSeconds int `json:"websocket_timeout_seconds,omitempty"`
	// RetentionDays is how many days of collected items and operational history
	// to keep. Omitted or <= 0 defaults to DefaultRetentionDays.
	RetentionDays int `json:"retention_days,omitempty"`
	// FxEmbedEnabled prefers the free FxEmbed/FxTwitter API for X/Twitter
	// scraping. It is opt-in; when off (or when the API is rate-limited or
	// fails), X scraping falls back to the browser extension.
	FxEmbedEnabled bool `json:"fxembed_enabled,omitempty"`
	// FxEmbedAPIBase overrides the FxEmbed API host. Empty means
	// DefaultFxEmbedAPIBase.
	FxEmbedAPIBase string `json:"fxembed_api_base,omitempty"`
}

// FxEmbedConfig is the effective FxEmbed/FxTwitter API configuration.
type FxEmbedConfig struct {
	Enabled bool
	APIBase string
}

// NormalizeFxEmbedAPIBase trims whitespace/trailing slashes and falls back to
// the public API host when empty.
func NormalizeFxEmbedAPIBase(raw string) string {
	base := strings.TrimSpace(raw)
	if base == "" {
		return DefaultFxEmbedAPIBase
	}
	return strings.TrimRight(base, "/")
}

// FxEmbedSettings resolves the effective FxEmbed configuration. An explicit
// FXEMBED_API_BASE environment variable wins and enables the API; otherwise
// the desktop setting controls it. Off by default so the browser extension
// remains the default path.
func FxEmbedSettings() FxEmbedConfig {
	if raw := strings.TrimSpace(os.Getenv(FxEmbedAPIBaseEnv)); raw != "" {
		return FxEmbedConfig{Enabled: true, APIBase: NormalizeFxEmbedAPIBase(raw)}
	}
	s := LoadDesktopSettings()
	return FxEmbedConfig{
		Enabled: s.FxEmbedEnabled,
		APIBase: NormalizeFxEmbedAPIBase(s.FxEmbedAPIBase),
	}
}

// WebsocketTimeout returns the effective browser WebSocket timeout in seconds.
func (s DesktopSettings) WebsocketTimeout() int {
	return ClampWebsocketTimeoutSeconds(s.WebsocketTimeoutSeconds)
}

// RetentionDaysValue returns the effective retention window in days.
func (s DesktopSettings) RetentionDaysValue() int {
	return ClampRetentionDays(s.RetentionDays)
}

// ServeAPI reports whether the HTTP API service is enabled in the desktop app.
func (s DesktopSettings) ServeAPI() bool {
	if s.APIEnabled == nil {
		return true
	}
	return *s.APIEnabled
}

// ServeMCP reports whether the MCP server is enabled in the desktop app.
func (s DesktopSettings) ServeMCP() bool {
	if s.MCPEnabled == nil {
		return true
	}
	return *s.MCPEnabled
}

const desktopSettingsFile = "desktop-settings.json"

// DesktopSettingsPath resolves the config file. The desktop shell always chdirs
// into the data directory, so the environment variable is only needed by the
// HTTP handler that may run on a different goroutine.
func DesktopSettingsPath() string {
	dir := os.Getenv("GRABBY_DESKTOP_DATA_DIR")
	if dir == "" {
		return desktopSettingsFile
	}
	return filepath.Join(dir, desktopSettingsFile)
}

// DesktopDataDir reports the directory that holds grabby.db and
// desktop-settings.json. The desktop shell chdirs into it before the server
// starts, so the working directory is authoritative.
func DesktopDataDir() string {
	if dir := os.Getenv("GRABBY_DESKTOP_DATA_DIR"); dir != "" {
		return dir
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}

func LoadDesktopSettings() DesktopSettings {
	b, err := os.ReadFile(DesktopSettingsPath())
	if err != nil {
		return DesktopSettings{Version: 1}
	}
	var s DesktopSettings
	if err := json.Unmarshal(b, &s); err != nil {
		return DesktopSettings{Version: 1}
	}
	if s.Version == 0 {
		s.Version = 1
	}
	return s
}

var desktopSettingsWrite sync.Mutex

// UpdateDesktopSettings serializes preference edits in the embedded server and UI.
func UpdateDesktopSettings(update func(*DesktopSettings) error) (DesktopSettings, error) {
	desktopSettingsWrite.Lock()
	defer desktopSettingsWrite.Unlock()
	settings := LoadDesktopSettings()
	if err := update(&settings); err != nil {
		return settings, err
	}
	return settings, saveDesktopSettings(settings)
}

func saveDesktopSettings(s DesktopSettings) error {
	s.Version = 1
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	path := DesktopSettingsPath()
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	// The file may contain an API token, so keep it user-only and write it
	// atomically to avoid a truncated config after a crash.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
