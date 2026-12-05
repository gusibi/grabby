// Package curation defines domain types for custom information streams:
// saved feeds (channels), deterministic curation rules, user interest profiles,
// feedback signals, and cross-source story clusters.
package curation

import "time"

// CustomFeedFilter defines the query parameters saved by a CustomFeed channel.
type CustomFeedFilter struct {
	Mode           string   `json:"mode,omitempty"`            // all, unread, starred, quality, read_later
	Query          string   `json:"q,omitempty"`               // keyword search
	SourceIDs      []string `json:"source_ids,omitempty"`      // optional subset of sources
	SourceID       string   `json:"source_id,omitempty"`       // single source shortcut
	SourceCategory string   `json:"source_category,omitempty"` // topic group
	AICategory     string   `json:"ai_category,omitempty"`     // AI category
	ContentType    string   `json:"content_type,omitempty"`    // article, video, podcast, tweet, discussion, social
	ScoreMin       int      `json:"score_min,omitempty"`       // minimum AI score
	OnlyToday      bool     `json:"only_today,omitempty"`      // limit to today's items
	Cluster        bool     `json:"cluster,omitempty"`         // enable cross-source story clustering
}

// CustomFeed is a user-defined saved channel pinned to the sidebar.
type CustomFeed struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Icon       string           `json:"icon,omitempty"`
	Filter     CustomFeedFilter `json:"filter"`
	FilterJSON string           `json:"-"`
	SortOrder  int              `json:"sort_order"`
	CreatedAt  time.Time        `json:"created_at"`
	UpdatedAt  time.Time        `json:"updated_at"`
}

// CurationRule is a deterministic rule evaluated on newly ingested items.
//   - MatchType: "source_id", "keyword", "author", "domain", "regex"
//   - Action: "vip" (must-read / force into digest), "mute" (hide & skip AI),
//     "tag" (attach ActionValue tag), "boost" (add +2 relevance)
type CurationRule struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Enabled     bool      `json:"enabled"`
	Priority    int       `json:"priority"`
	MatchType   string    `json:"match_type"`
	MatchValue  string    `json:"match_value"`
	Action      string    `json:"action"`
	ActionValue string    `json:"action_value,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// RuleEvaluation summarizes the deterministic rule outcome for one item.
type RuleEvaluation struct {
	Muted      bool
	VIP        bool
	Boost      int
	AddedTags  []string
	Flags      []string
	MatchedIDs []int64
}

// UserFeedback records an explicit like/dislike/mute action on an item.
type UserFeedback struct {
	ID          int64     `json:"id"`
	ItemID      int64     `json:"item_id"`
	Action      string    `json:"action"` // "like", "dislike", "mute_keyword", "mute_source"
	TargetValue string    `json:"target_value,omitempty"`
	ItemTitle   string    `json:"item_title,omitempty"`
	ItemSource  string    `json:"item_source,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// UserInterestProfile captures what the user cares about so AI scoring and
// daily digests act as a personal editor rather than a generic news desk.
type UserInterestProfile struct {
	FocusTopics     []string `json:"focus_topics"`     // long-term areas of interest
	TrackingEvents  []string `json:"tracking_events"`  // short-term active topics
	MutedTopics     []string `json:"muted_topics"`     // topics to suppress
	DailyPreference string   `json:"daily_preference"` // free-form editorial preference
}
