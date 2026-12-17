// Package ingestion defines the standalone, pluggable data-source factory
// contract. Adding a new data source only requires implementing Provider and
// registering it with a Registry; the HTTP API, scheduler, storage pipeline,
// and UI form all consume ProviderDescriptor without protocol changes.
package ingestion

import (
	"context"
	"encoding/json"

	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
)

// FieldType identifies how a ProviderDescriptor config field should be validated
// and rendered by clients.
type FieldType string

const (
	FieldString FieldType = "string"
	FieldInt    FieldType = "int"
	FieldBool   FieldType = "bool"
	FieldSelect FieldType = "select"
)

// FieldOption is one selectable choice for a FieldSelect config field.
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FieldSpec describes one JSON key inside source.Config so clients can render
// and validate configuration forms dynamically.
type FieldSpec struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Type        FieldType     `json:"type"`
	Required    bool          `json:"required,omitempty"`
	Default     any           `json:"default,omitempty"`
	Options     []FieldOption `json:"options,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	HelpText    string        `json:"help_text,omitempty"`
	Advanced    bool          `json:"advanced,omitempty"`
}

// ProviderDescriptor is the self-describing metadata exposed over the public
// API (GET /api/sources/providers) so outer layers never hardcode source types.
type ProviderDescriptor struct {
	Type            string      `json:"type"`
	Name            string      `json:"name"`
	Description     string      `json:"description,omitempty"`
	RequiresBrowser bool        `json:"requires_browser"`
	DefaultCategory string      `json:"default_category,omitempty"`
	URLRequired     bool        `json:"url_required"`
	URLPlaceholder  string      `json:"url_placeholder,omitempty"`
	ConfigSchema    []FieldSpec `json:"config_schema,omitempty"`
}

// HealthHint lets a Provider signal source-level health conditions (for example
// expired browser cookies) back to the unified ingestion engine.
type HealthHint struct {
	Pending bool   `json:"pending,omitempty"`
	State   string `json:"state"` // "", "ok", "warning", "auth_expired", "error"
	Message string `json:"message,omitempty"`
}

// ItemReport records the per-item outcome of a Provider fetch for fetch_log_items.
type ItemReport struct {
	ItemID     int64
	Title      string
	URL        string
	Category   string
	Status     string
	Reason     string
	ErrorStage string
	Texts      []source.FetchTextResult
}

// FetchRequest is the standardized input passed to every Provider.
type FetchRequest struct {
	Source  source.Source
	Trigger string
}

// FetchResult is the standardized output returned by every Provider.
type FetchResult struct {
	Items              []item.ScrapedItem
	Reports            []ItemReport
	Health             *HealthHint
	HandledPersistence bool
	AddedCount         int
	NotModified        bool
	OverrideStatus     string
	// SummaryNote is appended to the fetch log summary for diagnostics that
	// do not belong to a single item (for example intercepted X responses).
	SummaryNote string
}

// Provider is the single interface every data source implements.
type Provider interface {
	Descriptor() ProviderDescriptor
	ValidateConfig(raw json.RawMessage) error
	Fetch(ctx context.Context, req FetchRequest) (*FetchResult, error)
}

// ProviderFactory constructs a Provider instance for the Registry.
type ProviderFactory func() Provider
