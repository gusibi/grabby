package curation

import (
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode"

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
	Media              []string `json:",omitempty"`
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
type SentenceRef struct {
	Text       string     `json:"text"`
	Citations  []int      `json:"citations,omitempty"`
	Evidence   []Evidence `json:"evidence,omitempty"`
	Unverified bool       `json:"unverified,omitempty"`
	Note       string     `json:"note,omitempty"`
}

func normalizeSentenceKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FilterSentenceRefs keeps only references whose sentence still appears in the
// edited draft, so manual edits do not leave stale per-sentence citations.
func FilterSentenceRefs(refs []SentenceRef, draft string) []SentenceRef {
	if len(refs) == 0 {
		return nil
	}
	haystack := normalizeSentenceKey(draft)
	if haystack == "" {
		return nil
	}
	out := make([]SentenceRef, 0, len(refs))
	for _, ref := range refs {
		key := normalizeSentenceKey(ref.Text)
		if key == "" || !strings.Contains(haystack, key) {
			continue
		}
		out = append(out, ref)
	}
	if len(out) == 0 {
		return nil
	}
	return out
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
	Platform, Format   string        `json:",omitempty"`
	TitleOptions       []string      `json:",omitempty"`
	Checks             []string      `json:",omitempty"`
	SentenceRefs       []SentenceRef `json:",omitempty"`
}

type RewriteRequest struct {
	ID          int64
	Revision    int64
	Title       string
	Draft       string
	Platform    string `json:",omitempty"`
	Format      string `json:",omitempty"`
	Instruction string
	CardIndex   *int        `json:",omitempty"`
	Cards       []DraftCard `json:",omitempty"`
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
	TemplateID, TemplateName                  string `json:",omitempty"`
	PublishedAt                               *time.Time
	Pitches                                   []Pitch
	TitleOptions                              []string `json:",omitempty"`
	Checks                                    []string `json:",omitempty"`
	Title, Reason, Draft, Format, Model, Goal string
	Question, Feed                            string
	Evidence                                  []Evidence
	SentenceRefs                              []SentenceRef `json:",omitempty"`
	Created                                   time.Time
}

type Generation struct {
	WorkspaceID        int64
	ItemIDs            []int64
	Format             string
	Question, Comments string
	Angle, Platform    string
	Tone               string `json:",omitempty"`
	TemplateID         string `json:",omitempty"`
	Notes              string `json:",omitempty"`
}

// Snapshot stores membership, not article text. Overlapping item IDs keep
// a story comparable when a higher-quality article replaces its lead.
type Snapshot struct {
	At         time.Time         `json:",omitempty"`
	Trigger    string            `json:",omitempty"`
	Metrics    map[int64]Metrics `json:",omitempty"`
	Groups     []TopicSample     `json:",omitempty"`
	Count      int               `json:",omitempty"`
	GroupCount int               `json:",omitempty"`
}

// CompactSnapshot drops fields historical runs never read. It keeps the
// membership/score fields used by rank comparisons and the run-history list.
func CompactSnapshot(run Snapshot) Snapshot {
	if run.GroupCount == 0 {
		run.GroupCount = len(run.Groups)
	}
	run.Metrics = nil
	if len(run.Groups) == 0 {
		run.Groups = nil
		return run
	}
	groups := make([]TopicSample, len(run.Groups))
	for i, g := range run.Groups {
		groups[i] = TopicSample{
			Title:              g.Title,
			IDs:                g.IDs,
			Rank:               g.Rank,
			Sources:            g.Sources,
			IndependentSources: g.IndependentSources,
			Score:              g.Score,
			CrossScore:         g.CrossScore,
			Accelerating:       g.Accelerating,
			Momentum:           g.Momentum,
			Engagement:         g.Engagement,
			Velocity:           g.Velocity,
			Boost:              g.Boost,
			Quality:            g.Quality,
		}
	}
	run.Groups = groups
	return run
}

// TrimSnapshotForDisplay shrinks a historical snapshot before it is sent with
// a board. The previous snapshot keeps the membership/rank/source fields used
// for comparisons; older ones only need their first three titles for the run
// history card plus GroupCount for the displayed total.
func TrimSnapshotForDisplay(run Snapshot, keepComparison bool) Snapshot {
	if run.GroupCount == 0 {
		run.GroupCount = len(run.Groups)
	}
	if keepComparison {
		groups := make([]TopicSample, len(run.Groups))
		for i, g := range run.Groups {
			title := ""
			if i < 3 {
				title = g.Title
			}
			groups[i] = TopicSample{Title: title, IDs: g.IDs, Rank: g.Rank, Sources: g.Sources}
		}
		run.Groups = groups
		return run
	}
	n := min(3, len(run.Groups))
	groups := make([]TopicSample, n)
	for i := 0; i < n; i++ {
		groups[i] = TopicSample{Title: run.Groups[i].Title}
	}
	run.Groups = groups
	return run
}

// TopicTotal is the number of topics the snapshot contained, even after
// display trimming shortened Groups.
func (s Snapshot) TopicTotal() int {
	if s.GroupCount > 0 {
		return s.GroupCount
	}
	return len(s.Groups)
}

type TopicSample struct {
	AwaitingSample                bool `json:",omitempty"`
	FirstPublished                time.Time
	Estimated                     bool     `json:",omitempty"`
	Accelerating                  bool     `json:",omitempty"`
	Platforms, RisingPlatforms    []string `json:",omitempty"`
	CrossScore, SourceScore       int      `json:",omitempty"`
	Growth                        []Growth `json:",omitempty"`
	Momentum                      int      `json:",omitempty"`
	Engagement                    int      `json:",omitempty"`
	Velocity                      int      `json:",omitempty"`
	Boost                         int      `json:",omitempty"`
	IDs                           []int64
	Sources                       int    `json:",omitempty"`
	IndependentSources            int    `json:",omitempty"`
	Rank, Score, Quality, Recency int    `json:",omitempty"`
	RawQuality                    int    `json:",omitempty"`
	PrimaryPlatform               string `json:",omitempty"`
	Noise                         bool   `json:",omitempty"`
	Latest                        time.Time
	Title                         string `json:",omitempty"`
}

// MarshalJSON omits zero timestamps, which encoding/json's omitempty does not
// treat as empty for struct values. Slim snapshots otherwise carry two
// useless "0001-01-01" strings per topic.
func (t TopicSample) MarshalJSON() ([]byte, error) {
	type plain TopicSample
	aux := struct {
		FirstPublished *time.Time `json:",omitempty"`
		Latest         *time.Time `json:",omitempty"`
		*plain
	}{plain: (*plain)(&t)}
	if !t.FirstPublished.IsZero() {
		aux.FirstPublished = &t.FirstPublished
	}
	if !t.Latest.IsZero() {
		aux.Latest = &t.Latest
	}
	return json.Marshal(aux)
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
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	ErrorKind     string     `json:"error_kind,omitempty"`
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

// MaxScoreWeight caps every workspace scoring dimension. Weights multiply
// the raw points of a dimension; 1 keeps the standard formula.
const MaxScoreWeight = 5.0

// ScoreWeights tunes how a workspace ranks topics. Each field multiplies one
// dimension of the default score, so all 1s reproduce the standard ranking.
type ScoreWeights struct {
	Heat      float64
	Growth    float64
	Quality   float64
	Freshness float64
	Sources   float64
}

func DefaultScoreWeights() ScoreWeights {
	return ScoreWeights{Heat: 1, Growth: 1, Quality: 1, Freshness: 1, Sources: 1}
}

func TrendScoreWeights() ScoreWeights {
	return ScoreWeights{Heat: 3, Growth: 3, Quality: 0.5, Freshness: 2, Sources: 1}
}

func QualityScoreWeights() ScoreWeights {
	return ScoreWeights{Heat: 0.5, Growth: 0.5, Quality: 5, Freshness: 0.5, Sources: 1}
}

func (w ScoreWeights) IsDefault() bool { return w == DefaultScoreWeights() }

func (w ScoreWeights) Valid() bool {
	return validWeight(w.Heat) && validWeight(w.Growth) && validWeight(w.Quality) && validWeight(w.Freshness) && validWeight(w.Sources)
}

func (w ScoreWeights) Clamped() ScoreWeights {
	return ScoreWeights{
		Heat:      clampWeight(w.Heat),
		Growth:    clampWeight(w.Growth),
		Quality:   clampWeight(w.Quality),
		Freshness: clampWeight(w.Freshness),
		Sources:   clampWeight(w.Sources),
	}
}

func validWeight(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= MaxScoreWeight
}

func clampWeight(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return min(v, MaxScoreWeight)
}

type Brief struct {
	Samples []string
	item.EditorialFilter
	Accounts, Audience, Style, Avoid string
	Platform                         string `json:",omitempty"`
	Posts, Articles, Videos          int
	Weights                          *ScoreWeights `json:",omitempty"`
}

// Scoring returns the effective weights. Older workspaces without stored
// weights keep the standard formula.
func (b Brief) Scoring() ScoreWeights {
	if b.Weights == nil {
		return DefaultScoreWeights()
	}
	return b.Weights.Clamped()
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
	weights := w.Brief.Scoring()
	if len(w.Brief.Groups) == 0 && len(w.Brief.SourceIDs) == 0 && w.Brief.Include == "" && w.Brief.Exclude == "" && w.Brief.Hours == 0 && w.Brief.Accounts == "" && weights.IsDefault() {
		return w.Feed
	}
	parts := []any{w.Feed, w.Brief.EditorialFilter, w.Brief.Accounts}
	if !weights.IsDefault() {
		parts = append(parts, weights)
	}
	data, _ := json.Marshal(parts)
	return string(data)
}
