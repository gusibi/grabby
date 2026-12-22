package curation

import "time"

// SelectionAudit explains why recent items from a workspace's bound sources
// were selected into or excluded from the workspace's candidate pool.
type SelectionAudit struct {
	WorkspaceID   int64                  `json:"workspace_id"`
	GeneratedAt   time.Time              `json:"generated_at"`
	Hours         int                    `json:"hours"`
	Include       string                 `json:"include,omitempty"`
	Exclude       string                 `json:"exclude,omitempty"`
	FeedID        string                 `json:"feed_id,omitempty"`
	BoundSources  int                    `json:"bound_sources"`
	TotalChecked  int                    `json:"total_checked"`
	SelectedCount int                    `json:"selected_count"`
	ExcludedCount int                    `json:"excluded_count"`
	IgnoredCount  int                    `json:"ignored_count"`
	ReasonCounts  []SelectionReasonCount `json:"reason_counts"`
	Items         []SelectionAuditItem   `json:"items"`
}

// SelectionReasonCount aggregates how many audited items fell into each outcome.
type SelectionReasonCount struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// SelectionAuditItem describes one item inspected against the workspace rules.
type SelectionAuditItem struct {
	ItemID        int64      `json:"item_id,omitempty"`
	SourceID      string     `json:"source_id"`
	SourceName    string     `json:"source_name"`
	SourceType    string     `json:"source_type,omitempty"`
	Title         string     `json:"title"`
	URL           string     `json:"url"`
	Category      string     `json:"category,omitempty"`
	PublishedAt   *time.Time `json:"published_at,omitempty"`
	FetchedAt     *time.Time `json:"fetched_at,omitempty"`
	FetchStatus   string     `json:"fetch_status,omitempty"`
	Status        string     `json:"status"` // selected, excluded, ignored
	ReasonCode    string     `json:"reason_code"`
	Reason        string     `json:"reason"`
	Reasons       []string   `json:"reasons,omitempty"`
	FromLatestRun bool       `json:"from_latest_run,omitempty"`
	Override      string     `json:"override,omitempty"`
}
