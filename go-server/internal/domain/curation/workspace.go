package curation

import (
	"encoding/json"
	"strings"
	"time"

	"go-server/internal/domain/item"
)

type Workspace struct {
	Brief            Brief
	ID               int64
	Name, Goal, Feed string
	DailyAt          string
	Archived         bool
}

type Evidence struct {
	ID                 int64
	Title, URL, Source string
}

// TopicKey is the AI-assigned identity of one item's topic.
// Key is the exact clustering key; ParentKey is a broader product/subject
// roll-up used only for display and navigation, never for merging.
type TopicKey struct {
	Key       string `json:"key"`
	ParentKey string `json:"parent_key,omitempty"`
}

type Pitch struct {
	Title, Reason, Format, Hook string
	Angles                      []string
	Citation                    int
	ItemID                      int64
}
type Observation struct {
	At      time.Time
	Metrics Metrics
}
type Growth struct {
	Hours   int
	Elapsed float64
	Delta   int
	Metric  string
	Points  int
	ItemID  int64
}
type DraftEdit struct {
	Trash              *bool `json:",omitempty"`
	Feedback           *Metrics
	ID, Revision       int64
	Title, Draft, Link string
}

func (r Result) IsDraft() bool {
	return r.Format == "post" || r.Format == "article" || r.Format == "script" || r.Format == "outline"
}

type Result struct {
	Trashed                                   bool `json:",omitempty"`
	Records                                   []Observation
	Captured                                  []Observation `json:",omitempty"`
	ID, Revision                              int64
	TopicID                                   string `json:",omitempty"`
	Platform, Link                            string
	PublishedAt                               *time.Time
	Pitches                                   []Pitch
	Title, Reason, Draft, Format, Model, Goal string
	Question, Feed                            string
	Evidence                                  []Evidence
	Created                                   time.Time
}

type Generation struct {
	WorkspaceID        int64
	ItemIDs            []int64
	Format             string
	Question, Comments string
	Angle, Platform    string
	Notes              string `json:",omitempty"`
}

// Snapshot stores membership, not article text. Overlapping item IDs keep
// a story comparable when a higher-quality article replaces its lead.
type Snapshot struct {
	At      time.Time
	Trigger string
	Metrics map[int64]Metrics
	Groups  []TopicSample
	Count   int
}
type TopicSample struct {
	AwaitingSample                bool
	FirstPublished                time.Time
	Estimated, Accelerating       bool
	Platforms, RisingPlatforms    []string
	CrossScore, SourceScore       int
	Growth                        []Growth
	Momentum                      int
	Engagement                    int
	Velocity                      int
	Boost                         int
	IDs                           []int64
	Sources                       int
	Rank, Score, Quality, Recency int
	Latest                        time.Time
	Title                         string
}
type WorkspaceSourceStatus struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Type          string     `json:"type"`
	Category      string     `json:"category"`
	Enabled       bool       `json:"enabled"`
	Included      bool       `json:"included"`
	Direct        bool       `json:"direct"`
	RecentItems   int        `json:"recent_items"`
	LastFetchedAt *time.Time `json:"last_fetched_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

type CollectSourceResult struct {
	SourceID string `json:"source_id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Added    int    `json:"added"`
	Updated  int    `json:"updated"`
	Status   string `json:"status"`
	Summary  string `json:"summary,omitempty"`
	Error    string `json:"error,omitempty"`
}

type WorkspaceCollectResponse struct {
	Results []CollectSourceResult `json:"results"`
	Board   WorkspaceBoard        `json:"board"`
}

type CreatorSummary struct {
	Author     string     `json:"author"`
	Platform   string     `json:"platform"`
	Posts      int        `json:"posts"`
	PeakMetric int        `json:"peak_metric"`
	MetricUnit string     `json:"metric_unit,omitempty"`
	LatestAt   *time.Time `json:"latest_at,omitempty"`
	Benchmark  bool       `json:"benchmark,omitempty"`
}

type WorkspaceBoard struct {
	Benchmarks       []item.ScrapedItemWithAI
	Items            []item.ScrapedItemWithAI
	Runs             []Snapshot
	States           map[int64]string
	Sources          []WorkspaceSourceStatus `json:",omitempty"`
	SuggestedSources []WorkspaceSourceStatus `json:",omitempty"`
	Creators         []CreatorSummary        `json:"creators,omitempty"`
	ClusteredCount   int                     `json:"clustered_count"`
	DailyBoards      []DailyBoard            `json:"daily_boards,omitempty"`
	PersistentTopics []PersistentTopic       `json:"persistent_topics,omitempty"`
	Freshness        *DataFreshness          `json:"freshness,omitempty"`
}
type TopicUpdate struct {
	IDs   []int64
	State string
}

type Brief struct {
	Samples []string
	item.EditorialFilter
	Accounts, Audience, Style, Avoid string
	Posts, Articles, Videos          int
}

func (b Brief) Total() int { return b.Posts + b.Articles + b.Videos }
func (b Brief) Matches(author string) bool {
	author = strings.TrimPrefix(strings.TrimSpace(author), "@")
	for _, v := range item.Terms(b.Accounts) {
		if author != "" && strings.EqualFold(strings.TrimPrefix(v, "@"), author) {
			return true
		}
	}
	return false
}
func (w Workspace) Scope() string {
	if len(w.Brief.Groups) == 0 && len(w.Brief.SourceIDs) == 0 && w.Brief.Include == "" && w.Brief.Exclude == "" && w.Brief.Hours == 0 && w.Brief.Accounts == "" {
		return w.Feed
	}
	data, _ := json.Marshal([]any{w.Feed, w.Brief.EditorialFilter, w.Brief.Accounts})
	return string(data)
}
