package curation

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	DefaultDailyPickLimit          = 5
	DefaultPersistentMinDays       = 2
	DefaultDailyBoardRetain        = 30
	DefaultWorkspaceCandidateLimit = 500
)

type DailyBoard struct {
	WorkspaceID  int64       `json:"workspace_id"`
	Day          string      `json:"day"` // local date YYYY-MM-DD
	GeneratedAt  time.Time   `json:"generated_at"`
	Trigger      string      `json:"trigger"`      // scheduled | manual | live
	Completeness string      `json:"completeness"` // complete | partial | empty
	MissingNote  string      `json:"missing_note,omitempty"`
	Scope        string      `json:"scope"`
	ScopeLabel   string      `json:"scope_label,omitempty"`
	Picks        []DailyPick `json:"picks"`
}

type DailyPick struct {
	TopicID         string             `json:"topic_id"`
	MatchBasis      string             `json:"match_basis,omitempty"` // new | item_id | canonical_url | event_key | title_similarity
	Rank            int                `json:"rank"`
	Score           int                `json:"score"`
	Title           string             `json:"title"`
	Reason          string             `json:"reason,omitempty"`
	Sources         int                `json:"sources"`
	ItemIDs         []int64            `json:"item_ids"`
	EventKey        string             `json:"event_key,omitempty"`
	ParentKey       string             `json:"parent_key,omitempty"`
	Evidence        []Evidence         `json:"evidence,omitempty"`
	BaselineMetrics map[int64]Metrics  `json:"baseline_metrics,omitempty"`
	Status          string             `json:"status,omitempty"`  // "" | adopted | done | ignored | drafted
	Verdict         string             `json:"verdict,omitempty"` // "" | worth | irrelevant
	FollowUp        *DailyPickFollowUp `json:"follow_up,omitempty"`
}

type CounterFollowUp struct {
	ItemID     int64     `json:"item_id"`
	Platform   string    `json:"platform"`
	Metric     string    `json:"metric"` // views | saves | likes | score
	Baseline   int       `json:"baseline"`
	Latest     int       `json:"latest"`
	Delta      int       `json:"delta"`
	SampledAt  time.Time `json:"sampled_at,omitempty"`
	SampleNote string    `json:"sample_note,omitempty"` // growing | flat | no_sample
}

type DailyPickFollowUp struct {
	NextDayDay            string            `json:"next_day,omitempty"`
	NextDayRank           int               `json:"next_day_rank"` // >0 ranked, 0 not on board, -1 day not recorded
	Day3Day               string            `json:"day3,omitempty"`
	Day3Rank              int               `json:"day3_rank"`
	ScopeChanged          bool              `json:"scope_changed,omitempty"`
	NewIndependentSources int               `json:"new_independent_sources,omitempty"`
	Counters              []CounterFollowUp `json:"counters,omitempty"`
}

type DayRank struct {
	Day         string `json:"day"`
	Rank        int    `json:"rank"`
	Provisional bool   `json:"provisional,omitempty"`
}

type PersistentTopic struct {
	TopicID     string     `json:"topic_id"`
	Title       string     `json:"title"`
	StreakDays  int        `json:"streak_days"`
	Provisional bool       `json:"provisional,omitempty"`
	Trajectory  []DayRank  `json:"trajectory"`
	LatestScore int        `json:"latest_score"`
	ItemIDs     []int64    `json:"item_ids"`
	Evidence    []Evidence `json:"evidence,omitempty"`
	Status      string     `json:"status,omitempty"`
	DraftID     int64      `json:"draft_id,omitempty"`
	Written     bool       `json:"written,omitempty"`
}

type DataFreshness struct {
	LastCheckedAt  *time.Time `json:"last_checked_at,omitempty"`
	LastAddedAt    *time.Time `json:"last_added_at,omitempty"`
	RankedAt       time.Time  `json:"ranked_at"`
	EnabledSources int        `json:"enabled_sources"`
	FailedSources  []string   `json:"failed_sources,omitempty"`
	PendingSources int        `json:"pending_sources,omitempty"`
	CandidateLimit int        `json:"candidate_limit"`
	RawItemCount   int        `json:"raw_item_count"`
	HasMore        bool       `json:"has_more,omitempty"`
	TodayAdded     int        `json:"today_added"`
}

// PickInput is the minimal item info needed for shared dailyPicks selection.
type PickInput struct {
	Sample   TopicSample
	ItemURLs map[int64]string
	Titles   map[int64]string
	PubTimes map[int64]*time.Time
	Status   string
}

// TopicCoverage reports whether any active (non-trashed) draft covers the topic
// and whether a newer item arrived after the latest draft was created.
func TopicCoverage(topicID string, itemIDs []int64, urls map[int64]string, titles map[int64]string, pubTimes map[int64]*time.Time, results []Result) (known bool, freshID int64, draftID int64) {
	var last time.Time
	var unseen []int64
	for _, id := range itemIDs {
		found := false
		u := strings.TrimSpace(urls[id])
		t := strings.TrimSpace(titles[id])
		for _, r := range results {
			if r.Trashed || !r.IsDraft() {
				continue
			}
			matched := false
			if topicID != "" && r.TopicID != "" && r.TopicID == topicID {
				matched = true
			}
			if !matched {
				for _, e := range r.Evidence {
					if id == e.ID ||
						(t != "" && strings.EqualFold(t, strings.TrimSpace(r.Title))) ||
						(u != "" && u == strings.TrimSpace(e.URL)) ||
						(t != "" && strings.EqualFold(t, strings.TrimSpace(e.Title))) {
						matched = true
						break
					}
				}
			}
			if matched {
				found = true
				known = true
				if r.Created.After(last) || draftID == 0 {
					last = r.Created
					draftID = r.ID
				}
			}
		}
		if !found {
			unseen = append(unseen, id)
		}
	}
	if known && !last.IsZero() {
		for _, id := range unseen {
			if pt := pubTimes[id]; pt != nil && pt.After(last) {
				return true, id, draftID
			}
		}
	}
	return known, 0, draftID
}

// SelectDailyPicks is the single source of truth shared between backend daily
// board generation and frontend Today's Picks rendering.
func SelectDailyPicks(inputs []PickInput, results []Result, limit int) []int {
	if limit <= 0 {
		limit = DefaultDailyPickLimit
	}
	var out []int
	scores := make(map[int]int, len(inputs))
	for i, in := range inputs {
		if in.Status == "ignored" || in.Status == "done" {
			continue
		}
		known, freshID, _ := TopicCoverage("", in.Sample.IDs, in.ItemURLs, in.Titles, in.PubTimes, results)
		if known && freshID == 0 {
			continue
		}
		score := in.Sample.Score
		if in.Status == "adopted" {
			score += 30
		}
		scores[i] = score
		out = append(out, i)
	}
	sort.SliceStable(out, func(i, j int) bool { return scores[out[i]] > scores[out[j]] })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// ComputePersistentTopics computes consecutive natural-day streaks for topics
// appearing in daily boards (and optionally today's provisional live picks if
// today's official daily board has not been recorded yet).
func ComputePersistentTopics(boards []DailyBoard, livePicks []DailyPick, today string, states map[int64]string, results []Result, minDays int) []PersistentTopic {
	if minDays <= 0 {
		minDays = DefaultPersistentMinDays
	}
	byDay := make(map[string]DailyBoard, len(boards))
	for _, b := range boards {
		if b.Day != "" {
			byDay[b.Day] = b
		}
	}

	todayTime, err := time.Parse("2006-01-02", today)
	if err != nil {
		return nil
	}

	// Determine today's picks: official frozen board takes precedence over provisional live picks.
	var anchorPicks []DailyPick
	provisional := false
	if b, ok := byDay[today]; ok {
		anchorPicks = b.Picks
	} else if len(livePicks) > 0 {
		anchorPicks = livePicks
		provisional = true
	} else {
		return nil
	}

	var persistent []PersistentTopic
	for _, cur := range anchorPicks {
		if cur.TopicID == "" {
			continue
		}
		traj := []DayRank{{Day: today, Rank: cur.Rank, Provisional: provisional}}
		// Walk backward day by day; any missing day or absence breaks the streak.
		for offset := 1; offset < DefaultDailyBoardRetain; offset++ {
			prevDay := todayTime.AddDate(0, 0, -offset).Format("2006-01-02")
			prevBoard, ok := byDay[prevDay]
			if !ok {
				break
			}
			foundRank := 0
			for _, pp := range prevBoard.Picks {
				if pp.TopicID == cur.TopicID {
					foundRank = pp.Rank
					break
				}
			}
			if foundRank == 0 {
				break
			}
			traj = append(traj, DayRank{Day: prevDay, Rank: foundRank})
		}
		if len(traj) < minDays {
			continue
		}
		// Reverse trajectory to chronological order (oldest -> today).
		slices.Reverse(traj)

		// Determine current status & whether already covered by an active draft.
		status := cur.Status
		for _, id := range cur.ItemIDs {
			if st := states[id]; st != "" {
				status = st
				break
			}
		}
		urls := map[int64]string{}
		titles := map[int64]string{}
		for _, ev := range cur.Evidence {
			urls[ev.ID] = ev.URL
			titles[ev.ID] = ev.Title
		}
		known, _, draftID := TopicCoverage(cur.TopicID, cur.ItemIDs, urls, titles, nil, results)
		written := known || status == "done"

		persistent = append(persistent, PersistentTopic{
			TopicID:     cur.TopicID,
			Title:       cur.Title,
			StreakDays:  len(traj),
			Provisional: provisional,
			Trajectory:  traj,
			LatestScore: cur.Score,
			ItemIDs:     cur.ItemIDs,
			Evidence:    cur.Evidence,
			Status:      status,
			DraftID:     draftID,
			Written:     written,
		})
	}

	sort.SliceStable(persistent, func(i, j int) bool {
		if persistent[i].StreakDays != persistent[j].StreakDays {
			return persistent[i].StreakDays > persistent[j].StreakDays
		}
		return persistent[i].LatestScore > persistent[j].LatestScore
	})
	return persistent
}

// UnwrittenPersistentTodos filters persistent topics down to actionable todos
// (unwritten, not ignored, not done).
func UnwrittenPersistentTodos(list []PersistentTopic) []PersistentTopic {
	var out []PersistentTopic
	for _, p := range list {
		if p.Written || p.Status == "ignored" || p.Status == "done" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// FormatTrajectory renders a concise rank trajectory like "5 → 3 → 2".
func FormatTrajectory(traj []DayRank) string {
	parts := make([]string, len(traj))
	for i, d := range traj {
		parts[i] = fmt.Sprintf("%d", d.Rank)
	}
	return strings.Join(parts, " → ")
}
