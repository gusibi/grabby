// Package nativeui renders Grabby's desktop interface with MyGo's native UI
// toolkit (github.com/egoist/mygo/ui) instead of a system web view.
//
// The package talks to the HTTP server that runs in the same process over
// loopback. That keeps every existing handler (auth bypass, AI, scheduler,
// browser registry) as the single source of truth while the interface itself
// is drawn natively. Rich article/report HTML is the one place where a web
// view is still used, embedded inside the native reader pane.
package nativeui

import "time"

// Item mirrors domain/item.ScrapedItem plus the AI analysis columns returned by
// /open/api/items and /open/api/ai/items.
type Item struct {
	ID             int64      `json:"id"`
	SourceID       string     `json:"source_id"`
	OriginSource   string     `json:"origin_source"`
	Title          string     `json:"title"`
	URL            string     `json:"url"`
	Summary        string     `json:"summary"`
	Content        string     `json:"content"`
	Category       string     `json:"category"`
	SourceCategory string     `json:"source_category"`
	PublishedAt    *time.Time `json:"published_at"`
	FetchedAt      time.Time  `json:"fetched_at"`
	ReadStatus     int        `json:"read_status"`
	Starred        int        `json:"starred"`
	Tags           string     `json:"tags"`
	Metadata       string     `json:"metadata,omitempty"`

	AICategory     string     `json:"ai_category"`
	AISubcategory  string     `json:"ai_subcategory"`
	QualityScore   int        `json:"quality_score"`
	RelevanceScore int        `json:"relevance_score"`
	RuleFlags      string     `json:"rule_flags"`
	AISummary      string     `json:"ai_summary"`
	AIComment      string     `json:"ai_comment"`
	AITags         string     `json:"ai_tags"`
	AIModelUsed    string     `json:"ai_model_used"`
	AIProcessedAt  *time.Time `json:"ai_processed_at"`
}

// DisplaySummary is the AI summary when there is one, else the extracted one.
func (i Item) DisplaySummary() string {
	if i.AISummary != "" {
		return i.AISummary
	}
	return i.Summary
}

// DisplaySource is the label shown above a card title.
func (i Item) DisplaySource() string {
	if i.OriginSource != "" {
		return i.OriginSource
	}
	if i.SourceCategory != "" {
		return i.SourceCategory
	}
	return "Grabby"
}

type ItemsPage struct {
	Items      []Item `json:"items"`
	Cursor     string `json:"cursor"`
	NextCursor string `json:"next_cursor"`
	Success    bool   `json:"success"`
}

func (p ItemsPage) Next() string {
	if p.Cursor != "" {
		return p.Cursor
	}
	return p.NextCursor
}

type ItemDetail struct {
	Item        Item   `json:"item"`
	HTMLContent string `json:"html_content"`
	SummaryHTML string `json:"summary_html"`
}

type AnalysisEnvelope struct {
	Analysis *Analysis `json:"analysis"`
}

// TranslationResult is the reader's one-click translation: the title plus one
// string per body block, aligned by index with the source document.
type TranslationResult struct {
	Title        string   `json:"title"`
	Translations []string `json:"translations"`
	ModelUsed    string   `json:"model_used"`
}

// ChatMessage is one turn of the reader conversation sent to the AI.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Hidden  bool   `json:"-"`
}

type Analysis struct {
	ID            int64     `json:"id"`
	ItemID        int64     `json:"item_id"`
	AICategory    string    `json:"ai_category"`
	AISubcategory string    `json:"ai_subcategory"`
	QualityScore  int       `json:"quality_score"`
	AISummary     string    `json:"ai_summary"`
	AIComment     string    `json:"ai_comment"`
	AITags        string    `json:"ai_tags"`
	ModelUsed     string    `json:"model_used"`
	ProcessedAt   time.Time `json:"processed_at"`
}

type Health struct {
	Status           string    `json:"status"`
	BrowserConnected bool      `json:"browser_connected"`
	BrowserCount     int       `json:"browser_count"`
	Timestamp        time.Time `json:"timestamp"`
}

type ProviderFieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type ProviderFieldSpec struct {
	Key         string                `json:"key"`
	Label       string                `json:"label"`
	Type        string                `json:"type"` // string, int, bool, select
	Required    bool                  `json:"required,omitempty"`
	Default     any                   `json:"default,omitempty"`
	Options     []ProviderFieldOption `json:"options,omitempty"`
	Placeholder string                `json:"placeholder,omitempty"`
	HelpText    string                `json:"help_text,omitempty"`
	Advanced    bool                  `json:"advanced,omitempty"`
}

type ProviderDescriptor struct {
	Type            string              `json:"type"`
	Name            string              `json:"name"`
	Description     string              `json:"description,omitempty"`
	RequiresBrowser bool                `json:"requires_browser"`
	DefaultCategory string              `json:"default_category,omitempty"`
	URLRequired     bool                `json:"url_required"`
	URLPlaceholder  string              `json:"url_placeholder,omitempty"`
	ConfigSchema    []ProviderFieldSpec `json:"config_schema,omitempty"`
}

type SourceCount struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Total  int    `json:"total"`
	Unread int    `json:"unread"`
}

type Stats struct {
	TotalCount           int            `json:"total_count"`
	ReadLaterCount       int            `json:"read_later_count"`
	UnreadCount          int            `json:"unread_count"`
	StarredCount         int            `json:"starred_count"`
	TodayCount           int            `json:"today_count"`
	Categories           map[string]int `json:"categories"`
	SourceCategories     []string       `json:"source_categories"`
	SourceCategoryUnread map[string]int `json:"source_category_unread"`
	SourceCounts         []SourceCount  `json:"source_counts"`
}

type AICategory struct {
	Name     string  `json:"name"`
	Count    int     `json:"count"`
	AvgScore float64 `json:"avg_score"`
}

type CategoriesEnvelope struct {
	Categories []AICategory `json:"categories"`
}

type Source struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Type                string     `json:"type"`
	URL                 string     `json:"url"`
	Schedule            string     `json:"schedule"`
	Enabled             int        `json:"enabled"`
	DefaultCategory     string     `json:"default_category"`
	Config              string     `json:"config"`
	LastFetchAt         *time.Time `json:"last_fetch_at"`
	LastFetchStatus     *string    `json:"last_fetch_status"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	HealthState         string     `json:"health_state"`
	HealthMessage       string     `json:"health_message"`
	Category            string     `json:"category"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type SourceForm struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Type            string `json:"type"`
	URL             string `json:"url"`
	Schedule        string `json:"schedule"`
	DefaultCategory string `json:"default_category"`
	Config          string `json:"config"`
	Category        string `json:"category"`
}

type FetchLog struct {
	ID           int64      `json:"id"`
	SourceID     string     `json:"source_id"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	Status       string     `json:"status"`
	ItemsFound   int        `json:"items_found"`
	ItemsAdded   int        `json:"items_added"`
	ItemsUpdated int        `json:"items_updated"`
	ItemsSkipped int        `json:"items_skipped"`
	ItemsFailed  int        `json:"items_failed"`
	Trigger      string     `json:"trigger"`
	Summary      string     `json:"summary"`
	ErrorMessage string     `json:"error_message"`
}

type FetchTextResult struct {
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Source   string `json:"source"`
	URL      string `json:"url"`
	Language string `json:"language"`
	Chars    int    `json:"chars"`
	Reason   string `json:"reason"`
	Stage    string `json:"stage"`
}

type FetchLogItem struct {
	ID         int64             `json:"id"`
	LogID      int64             `json:"log_id"`
	SourceID   string            `json:"source_id"`
	ItemID     int64             `json:"item_id"`
	Title      string            `json:"title"`
	URL        string            `json:"url"`
	Category   string            `json:"category"`
	Status     string            `json:"status"`
	Reason     string            `json:"reason"`
	ErrorStage string            `json:"error_stage"`
	Texts      []FetchTextResult `json:"texts"`
}

type FetchLogDetail struct {
	Success bool           `json:"success"`
	Log     FetchLog       `json:"log"`
	Items   []FetchLogItem `json:"items"`
}

type Browser struct {
	ConnID string `json:"conn_id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Banned bool   `json:"banned"`
	Paused bool   `json:"paused,omitempty"`
}

type BrowserList struct {
	Browsers []Browser `json:"browsers"`
	Count    int       `json:"count"`
}

type ExtractRecord struct {
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	Chars     int       `json:"chars"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ExtractList struct {
	Items []ExtractRecord `json:"items"`
}

type CaptureLog struct {
	ID           int64     `json:"id"`
	Action       string    `json:"action"`
	Target       string    `json:"target"`
	Title        string    `json:"title"`
	Status       string    `json:"status"`
	Summary      string    `json:"summary"`
	Count        int       `json:"count"`
	ErrorMessage string    `json:"error_message"`
	DurationMS   int64     `json:"duration_ms"`
	CreatedAt    time.Time `json:"created_at"`
}

type CaptureLogList struct {
	Items []CaptureLog `json:"items"`
}

type DailyReport struct {
	Success        bool   `json:"success"`
	ID             int64  `json:"id"`
	ReportDate     string `json:"report_date"`
	ReportType     string `json:"report_type"`
	Title          string `json:"title"`
	Format         string `json:"format"`
	Content        string `json:"content"`
	HTMLContent    string `json:"html_content"`
	TotalItems     int    `json:"total_items"`
	QualityItems   int    `json:"quality_items"`
	ModelUsed      string `json:"model_used"`
	GeneratedAt    string `json:"generated_at"`
	CategoriesJSON string `json:"categories_summary"`
	PodcastScript  string `json:"podcast_script"`
	AudioPath      string `json:"audio_path"`
	AudioURL       string `json:"audio_url"`
	AudioBytes     int64  `json:"audio_bytes"`
	AudioDuration  int    `json:"audio_duration"`
	TTSProvider    string `json:"tts_provider"`
	TTSVoice       string `json:"tts_voice"`
	R2ReportURL    string `json:"r2_report_url"`
}

type ReportListItem struct {
	ID           int64     `json:"id"`
	ReportDate   string    `json:"report_date"`
	ReportType   string    `json:"report_type"`
	Title        string    `json:"title"`
	TotalItems   int       `json:"total_items"`
	QualityItems int       `json:"quality_items"`
	ModelUsed    string    `json:"model_used"`
	GeneratedAt  time.Time `json:"generated_at"`
}

type ReportList struct {
	Reports []ReportListItem `json:"reports"`
}

type TaskLog struct {
	ID           int64      `json:"id"`
	TaskType     string     `json:"task_type"`
	Target       string     `json:"target"`
	TriggerType  string     `json:"trigger_type"`
	Status       string     `json:"status"`
	Summary      string     `json:"summary"`
	ErrorMessage string     `json:"error_message"`
	DurationMS   int64      `json:"duration_ms"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

type TaskLogsEnvelope struct {
	Logs []TaskLog `json:"logs"`
}

type ProviderProfile struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Provider          string   `json:"provider"`
	APIKey            string   `json:"api_key"`
	Model             string   `json:"model"`
	Models            []string `json:"models"`
	BaseURL           string   `json:"base_url"`
	Disabled          bool     `json:"disabled"`
	Priority          int      `json:"priority"`
	RequestsPerMinute int      `json:"requests_per_minute"`
}

type AISettings struct {
	Enabled              bool              `json:"enabled"`
	Provider             string            `json:"provider"`
	APIKey               string            `json:"api_key"`
	Model                string            `json:"model"`
	Models               []string          `json:"models"`
	BaseURL              string            `json:"base_url"`
	QualityThreshold     int               `json:"quality_threshold"`
	SystemPrompt         string            `json:"system_prompt"`
	DailyPrompt          string            `json:"daily_prompt"`
	Strategy             string            `json:"strategy"`
	ActiveProfileID      string            `json:"active_profile_id"`
	Profiles             []ProviderProfile `json:"profiles"`
	MorningReportTime    string            `json:"morning_report_time"`
	EveningReportTime    string            `json:"evening_report_time"`
	MorningReportEnabled bool              `json:"morning_report_enabled"`
	EveningReportEnabled bool              `json:"evening_report_enabled"`

	TranslationProfileID      string `json:"translation_profile_id"`
	TranslationModel          string `json:"translation_model"`
	TranslationTargetLanguage string `json:"translation_target_language"`
	InterpretationProfileID   string `json:"interpretation_profile_id"`
	InterpretationModel       string `json:"interpretation_model"`

	ASRMode         string `json:"asr_mode"`
	ASRProvider     string `json:"asr_provider"`
	ASRBaseURL      string `json:"asr_base_url"`
	ASRAPIKey       string `json:"asr_api_key"`
	ASRModel        string `json:"asr_model"`
	ASRLocalCommand string `json:"asr_local_command"`

	TTSEnabled     bool   `json:"tts_enabled"`
	TTSProvider    string `json:"tts_provider"`
	TTSBaseURL     string `json:"tts_base_url"`
	TTSAPIKey      string `json:"tts_api_key"`
	TTSModel       string `json:"tts_model"`
	TTSVoice       string `json:"tts_voice"`
	TTSStylePrompt string `json:"tts_style_prompt"`

	R2Enabled           bool   `json:"r2_enabled"`
	R2AccountID         string `json:"r2_account_id"`
	R2AccessKeyID       string `json:"r2_access_key_id"`
	R2SecretAccessKey   string `json:"r2_secret_access_key"`
	R2BucketName        string `json:"r2_bucket_name"`
	R2PublicBaseURL     string `json:"r2_public_base_url"`
	R2Prefix            string `json:"r2_prefix"`
	PodcastTitle        string `json:"podcast_title"`
	PodcastDescription  string `json:"podcast_description"`
	PodcastAuthor       string `json:"podcast_author"`
	PodcastSiteURL      string `json:"podcast_site_url"`
	PodcastCoverURL     string `json:"podcast_cover_url"`
	PodcastScriptPrompt string `json:"podcast_script_prompt"`
}

type AISettingsEnvelope struct {
	Settings *AISettings `json:"settings"`
}

type AIStats struct {
	TotalProcessed int64   `json:"total_processed"`
	TotalPending   int64   `json:"total_pending"`
	AverageScore   float64 `json:"average_score"`
	QueueLength    int     `json:"queue_length"`
}

type UsageByDay struct {
	Day        string  `json:"day"`
	Requests   int64   `json:"requests"`
	Tokens     int64   `json:"tokens"`
	Cost       float64 `json:"cost"`
	AvgLatency float64 `json:"avg_latency_ms"`
}

type AIAnalysisCall struct {
	ConnectionID string    `json:"connection_id"`
	ModelID      string    `json:"model_id"`
	CreatedAt    time.Time `json:"created_at"`
}

type AIUsage struct {
	LatestAnalysis *AIAnalysisCall `json:"latest_analysis"`
	Days           int             `json:"days"`
	TotalRequests  int64           `json:"total_requests"`
	FailedRequests int64           `json:"failed_requests"`
	TotalTokens    int64           `json:"total_tokens"`
	Cost           float64         `json:"cost"`
	AvgLatencyMS   float64         `json:"avg_latency_ms"`
	ByDay          []UsageByDay    `json:"by_day"`
}

type UsageEnvelope struct {
	Summary *AIUsage `json:"summary"`
}

type DiscoverModelsResult struct {
	Success  bool   `json:"success"`
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Count    int    `json:"count"`
	Models   []struct {
		ID string `json:"id"`
	} `json:"models"`
}

// CatalogModel and CatalogProvider mirror the normalized models.dev snapshot
// served by /api/ai/catalog. The settings page uses them to offer model
// checkboxes instead of asking for model IDs by hand.
type CatalogModel struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Context      int64    `json:"context,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type CatalogProvider struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	API    string         `json:"api,omitempty"`
	Driver string         `json:"driver"`
	Models []CatalogModel `json:"models"`
}

type CatalogSnapshot struct {
	Success   bool              `json:"success"`
	Source    string            `json:"source"`
	Count     int               `json:"count"`
	Providers []CatalogProvider `json:"providers"`
}

type DesktopSettings struct {
	Success           bool   `json:"success"`
	DesktopMode       bool   `json:"desktop_mode"`
	DataDir           string `json:"data_dir"`
	Host              string `json:"host"`
	Port              int    `json:"port"`
	ActiveExternal    bool   `json:"active_external"`
	EnvForcedExternal bool   `json:"env_forced_external"`
	ExternalEnabled   bool   `json:"external_enabled"`
	TokenEnabled      bool   `json:"token_enabled"`
	APIToken          string `json:"api_token"`
	AuthRequired      bool   `json:"auth_required"`
	PortShifted       bool   `json:"port_shifted"`
	RestartRequired   bool   `json:"restart_required"`
	APIEnabled        bool   `json:"api_enabled"`
	MCPEnabled        bool   `json:"mcp_enabled"`
	RetentionDays     int    `json:"retention_days"`
	FxEmbedEnabled    bool   `json:"fxembed_enabled"`
	FxEmbedAPIBase    string `json:"fxembed_api_base"`
}

type ASToolStatus struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
}

type ASREnv struct {
	OS             string                  `json:"os"`
	Arch           string                  `json:"arch"`
	Tools          map[string]ASToolStatus `json:"tools"`
	LocalReady     bool                    `json:"local_ready"`
	CloudReady     bool                    `json:"cloud_ready"`
	InstallCommand string                  `json:"install_command"`
	ScriptPath     string                  `json:"script_path,omitempty"`
}

type ASREnvEnvelope struct {
	Env *ASREnv `json:"env"`
}

type TestResult struct {
	Success   bool   `json:"success"`
	Success2  bool   `json:"ok"`
	Message   string `json:"message"`
	Error     string `json:"error"`
	Model     string `json:"model"`
	Provider  string `json:"provider"`
	LatencyMS int64  `json:"latency_ms"`
	Score     int    `json:"score"`
	Summary   string `json:"summary"`
}

// EffectiveModels returns the profile's model list, tolerating profiles that
// only set the single Model field.
func (p ProviderProfile) EffectiveModels() []string {
	if len(p.Models) > 0 {
		return p.Models
	}
	if p.Model != "" {
		return []string{p.Model}
	}
	return nil
}

type CustomFeedFilter struct {
	Mode           string `json:"mode,omitempty"`
	Query          string `json:"q,omitempty"`
	SourceID       string `json:"source_id,omitempty"`
	SourceCategory string `json:"source_category,omitempty"`
	AICategory     string `json:"ai_category,omitempty"`
	ContentType    string `json:"content_type,omitempty"`
	ScoreMin       int    `json:"score_min,omitempty"`
	OnlyToday      bool   `json:"only_today,omitempty"`
	Cluster        bool   `json:"cluster,omitempty"`
}

type CustomFeed struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Icon      string           `json:"icon,omitempty"`
	Filter    CustomFeedFilter `json:"filter"`
	SortOrder int              `json:"sort_order"`
}

type CurationRule struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	Priority    int    `json:"priority"`
	MatchType   string `json:"match_type"`
	MatchValue  string `json:"match_value"`
	Action      string `json:"action"`
	ActionValue string `json:"action_value,omitempty"`
}

type UserInterestProfile struct {
	FocusTopics     []string `json:"focus_topics"`
	TrackingEvents  []string `json:"tracking_events"`
	MutedTopics     []string `json:"muted_topics"`
	DailyPreference string   `json:"daily_preference"`
}

type StoryCluster struct {
	Primary Item   `json:"primary"`
	Related []Item `json:"related,omitempty"`
}

type PluginManifest struct {
	Type            string              `json:"type"`
	Name            string              `json:"name"`
	Version         string              `json:"version,omitempty"`
	Author          string              `json:"author,omitempty"`
	Description     string              `json:"description,omitempty"`
	RequiresBrowser bool                `json:"requires_browser"`
	DefaultCategory string              `json:"default_category,omitempty"`
	Permissions     []string            `json:"permissions,omitempty"`
	ConfigSchema    []ProviderFieldSpec `json:"config_schema,omitempty"`
}

type PluginSecretStatus struct {
	Set    bool   `json:"set"`
	Masked string `json:"masked,omitempty"`
}

type PluginInfo struct {
	Type      string                        `json:"type"`
	FileName  string                        `json:"file_name"`
	Enabled   bool                          `json:"enabled"`
	Manifest  PluginManifest                `json:"manifest"`
	Secrets   map[string]PluginSecretStatus `json:"secrets,omitempty"`
	LoadError string                        `json:"load_error,omitempty"`
	UpdatedAt time.Time                     `json:"updated_at"`
}

type PluginListResponse struct {
	Plugins        []PluginInfo `json:"plugins"`
	PluginsDir     string       `json:"plugins_dir"`
	SampleTemplate string       `json:"sample_template"`
}

type PluginDryRunResult struct {
	Items      []Item   `json:"items"`
	Logs       []string `json:"logs"`
	DurationMs int64    `json:"duration_ms"`
	Error      string   `json:"error,omitempty"`
}
