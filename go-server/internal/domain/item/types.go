package item

import "time"

// ScrapedItem represents a single scraped content item.
type ScrapedItem struct {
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
	ReadStatus     int        `json:"read_status"` // 0-unread, 1-read, 2-read later
	Starred        int        `json:"starred"`     // 0-unstarred, 1-starred
	Muted          int        `json:"muted,omitempty"`
	Tags           string     `json:"tags"`
	Metadata       string     `json:"metadata,omitempty"`
	// Action is an optional provider write mode for this item: "" (legacy
	// richer-content upsert), "upsert" (create or update), "update" (update
	// only), or "delete" (remove by URL). Never persisted on the row.
	Action string `json:"action,omitempty"`
}

// SubscriptionScope selects configured sources, optionally in one exact group.
type SubscriptionScope struct {
	Only  bool    `json:"subscriptions_only,omitempty"`
	Group *string `json:"subscription_group,omitempty"`
}

// ItemsFilter represents filters when querying scraped items.
type ItemsFilter struct {
	Editorial EditorialFilter
	SubscriptionScope
	Category       string
	SourceCategory string
	SourceID       string
	ContentType    string
	Origin         string
	Q              string
	Starred        *int
	ReadStatus     *int
	ScoreMin       int
	Days           int
	// Since keeps items fetched at or after it, for a day's feed.
	Since  time.Time
	Cursor string
	Limit  int
	// OmitContent skips loading the (potentially megabyte-sized) article body.
	// Lists rarely need it: the detail view fetches the item separately, so
	// omitting it cuts both SQLite overflow-page reads and JSON payloads.
	// The zero value keeps the historical behavior of returning content.
	OmitContent bool
}

// AIItemsFilter represents filters when querying scraped items with AI analysis.
type AIItemsFilter struct {
	Editorial EditorialFilter
	SubscriptionScope
	AICategory     string
	SourceCategory string
	SourceID       string
	ContentType    string
	ScoreMin       int
	Days           int
	// Since keeps items fetched at or after it, for a day's feed.
	Since  time.Time
	Limit  int
	Cursor string
	// OmitContent skips the article body; see ItemsFilter.
	OmitContent bool
}

// SourceCount is one subscription source with how much content it holds. It
// feeds the library's "订阅源" filter, where unread counts make busy sources
// easy to pick without opening each one.
type SourceCount struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Total  int    `json:"total"`
	Unread int    `json:"unread"`
}

// ScrapedItemWithAI represents a scraped item along with its AI analysis details.
type ScrapedItemWithAI struct {
	ScrapedItem
	AICategory     string     `json:"ai_category"`
	AISubcategory  string     `json:"ai_subcategory"`
	QualityScore   int        `json:"quality_score"`
	RelevanceScore int        `json:"relevance_score,omitempty"`
	RuleFlags      string     `json:"rule_flags,omitempty"`
	AISummary      string     `json:"ai_summary"`
	AIComment      string     `json:"ai_comment"`
	AITags         string     `json:"ai_tags"`
	AIModelUsed    string     `json:"ai_model_used"`
	AIProcessedAt  *time.Time `json:"ai_processed_at"`
	EventKey       string     `json:"event_key,omitempty"`
	ParentKey      string     `json:"parent_key,omitempty"`
}
