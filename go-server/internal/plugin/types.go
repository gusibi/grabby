// Package plugin implements Grabby's built-in sandboxed JavaScript plugin
// runtime (powered by goja). Plugins are single .js files placed in Grabby's
// plugins directory; they export a manifest and fetch(ctx) function, consume
// the grabby.* Host SDK (browser, http, parse, store, ai, asr, tts, log), and
// dynamically register into internal/ingestion as standard Providers.
package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"go.uber.org/zap"

	"go-server/internal/application/transcribe"
	"go-server/internal/application/tts"
	domainai "go-server/internal/domain/ai"
	"go-server/internal/domain/capture"
	"go-server/internal/domain/item"
	"go-server/internal/ingestion"
)

// Manifest is the declarative header exported by every Grabby JS plugin.
type Manifest struct {
	Type            string                `json:"type"`
	Name            string                `json:"name"`
	Version         string                `json:"version,omitempty"`
	Author          string                `json:"author,omitempty"`
	Description     string                `json:"description,omitempty"`
	RequiresBrowser bool                  `json:"requires_browser"`
	DefaultCategory string                `json:"default_category,omitempty"`
	URLRequired     bool                  `json:"url_required"`
	URLPlaceholder  string                `json:"url_placeholder,omitempty"`
	Permissions     []string              `json:"permissions,omitempty"`
	ConfigSchema    []ingestion.FieldSpec `json:"config_schema,omitempty"`
}

// Descriptor converts the plugin manifest into the standard ingestion contract.
func (m Manifest) Descriptor() ingestion.ProviderDescriptor {
	return ingestion.ProviderDescriptor{
		Type:            m.Type,
		Name:            m.Name,
		Description:     m.Description,
		RequiresBrowser: m.RequiresBrowser,
		DefaultCategory: m.DefaultCategory,
		URLRequired:     m.URLRequired,
		URLPlaceholder:  m.URLPlaceholder,
		ConfigSchema:    m.ConfigSchema,
	}
}

// PluginInfo is the management view returned by the HTTP API and Settings UI.
type PluginInfo struct {
	Type      string                  `json:"type"`
	FileName  string                  `json:"file_name"`
	Enabled   bool                    `json:"enabled"`
	Manifest  Manifest                `json:"manifest"`
	Secrets   map[string]SecretStatus `json:"secrets,omitempty"`
	LoadError string                  `json:"load_error,omitempty"`
	UpdatedAt time.Time               `json:"updated_at"`
}

// DryRunResult is returned when testing a plugin from the Settings UI or API.
type DryRunResult struct {
	Items      []item.ScrapedItem    `json:"items"`
	Logs       []string              `json:"logs"`
	Health     *ingestion.HealthHint `json:"health,omitempty"`
	DurationMs int64                 `json:"duration_ms"`
	Error      string                `json:"error,omitempty"`
}

// --- Host dependency interfaces (keep plugin package decoupled & testable) ---

type StoreBackend interface {
	GetScrapedItemFullByURL(url string) (*item.ScrapedItem, error)
	GetSetting(key string, defaultVal string) (string, error)
	SaveSetting(key string, value string) error
}

type BrowserBackend interface {
	ResolveBrowserConnID(name string) (string, error)
	SendMessage(ctx context.Context, req *capture.BrowserRequest, targetConnID string) (*capture.BrowserResponse, error)
}

type AIBackend interface {
	CompleteForPlugin(ctx context.Context, prompt string, jsonSchema *json.RawMessage) (text string, model string, err error)
	Settings() domainai.AISettings
}

type ASRBackend interface {
	TranscribeMedia(ctx context.Context, mediaURL string, isPageURL bool) (string, error)
	CheckEnvironment() transcribe.EnvStatus
}

type TTSBackend interface {
	Synthesize(ctx context.Context, settings domainai.AISettings, text string) (*tts.Result, error)
}

// HostDeps bundles the host capabilities exposed to JS plugins via grabby.*.
type HostDeps struct {
	Store      StoreBackend
	Browser    BrowserBackend
	AI         AIBackend
	ASR        ASRBackend
	TTS        TTSBackend
	HTTPClient *http.Client
	AudioDir   string
	Logger     *zap.Logger
}
