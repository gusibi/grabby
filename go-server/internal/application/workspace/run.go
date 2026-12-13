package workspace

import (
	"fmt"
	"slices"
	"sort"
	"time"

	appcur "go-server/internal/application/curation"
	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

func Run(db *sqlite.Database, id int64, trigger string, now time.Time) (curation.WorkspaceBoard, error) {
	return RunWithStatus(db, id, trigger, now, "complete", "")
}

func RunWithStatus(db *sqlite.Database, id int64, trigger string, now time.Time, completeness, missingNote string) (curation.WorkspaceBoard, error) {
	var board curation.WorkspaceBoard
	list, err := db.Workspaces()
	if err != nil {
		return board, err
	}
	var w curation.Workspace
	for _, v := range list {
		if v.ID == id {
			w = v
			break
		}
	}
	if w.ID == 0 || w.Archived || (trigger == "scheduled" && (w.DailyAt == "" || w.DailyAt > now.Format("15:04"))) {
		return board, fmt.Errorf("inactive workspace")
	}
	var hasMore bool
	board.Items, hasMore, err = db.WorkspaceMaterialsWithMore(id)
	if err != nil {
		return board, err
	}
	board.Runs, err = db.WorkspaceRuns(id, w.Scope())
	if err != nil {
		return board, err
	}
	current := curation.Snapshot{At: now, Trigger: trigger, Count: len(board.Items)}
	current.Metrics = map[int64]curation.Metrics{}
	clustered := 0
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	todayAdded := 0
	var lastAdded *time.Time
	for _, it := range board.Items {
		current.Metrics[it.ID] = curation.ReadMetrics(it.Metadata, it.URL)
		if it.EventKey != "" {
			clustered++
		}
		if !it.FetchedAt.IsZero() {
			if !it.FetchedAt.In(now.Location()).Before(todayStart) {
				todayAdded++
			}
			if lastAdded == nil || it.FetchedAt.After(*lastAdded) {
				t := it.FetchedAt
				lastAdded = &t
			}
		}
	}
	board.ClusteredCount = clustered
	current.Groups, err = RankObserved(db, board.Items, now, w.Brief)
	if err != nil {
		return board, err
	}
	// Reopening an unchanged board should not erase its last meaningful delta.
	if trigger == "scheduled" || trigger == "manual" && w.DailyAt == "" && (len(board.Runs) == 0 || !slices.EqualFunc(current.Groups, board.Runs[0].Groups, sameTopic)) {
		if err = db.RecordWorkspaceRun(w, current); err != nil {
			return board, err
		}
		board.Runs, err = db.WorkspaceRuns(id, w.Scope())
		if err != nil {
			return board, err
		}
	}
	if (trigger == "view" || w.DailyAt != "") && trigger != "scheduled" && (len(board.Runs) == 0 || !slices.EqualFunc(current.Groups, board.Runs[0].Groups, sameTopic)) {
		current.Trigger = "view"
		board.Runs = append([]curation.Snapshot{current}, board.Runs...)
	}
	if len(board.Runs) > 0 {
		board.Runs[0].Groups = current.Groups
	}
	board.States, err = db.WorkspaceStates(id)
	if err != nil {
		return board, err
	}

	results, _ := db.WorkspaceResults(id)
	dailyBoards, _ := db.DailyBoards(id)
	today := now.Format("2006-01-02")
	livePicks := BuildDailyPicks(current.Groups, board.Items, board.States, results, dailyBoards, today)

	// Freeze the official daily board on scheduled runs (first run per calendar day wins).
	if trigger == "scheduled" {
		comp := completeness
		if comp == "" {
			comp = "complete"
		}
		if len(livePicks) == 0 && comp == "complete" {
			comp = "empty"
		}
		dbBoard := curation.DailyBoard{
			WorkspaceID:  id,
			Day:          today,
			GeneratedAt:  now,
			Trigger:      trigger,
			Completeness: comp,
			MissingNote:  missingNote,
			Scope:        w.Scope(),
			ScopeLabel:   scopeLabelFor(w),
			Picks:        livePicks,
		}
		if _, err := db.SaveDailyBoard(dbBoard); err == nil {
			dailyBoards, _ = db.DailyBoards(id)
		}
	}

	if trigger != "scheduled" {
		if w.Brief.Accounts != "" {
			board.Benchmarks, err = db.BenchmarkWeek(id)
			if err != nil {
				return board, err
			}
		}
		board.Sources, board.SuggestedSources, _ = db.WorkspaceSources(id)
		board.Creators, _ = db.WorkspaceCreators(id)

		fresh := &curation.DataFreshness{
			LastAddedAt:    lastAdded,
			RankedAt:       now,
			CandidateLimit: curation.DefaultWorkspaceCandidateLimit,
			RawItemCount:   len(board.Items),
			HasMore:        hasMore,
			TodayAdded:     todayAdded,
		}
		for _, src := range board.Sources {
			if !src.Enabled {
				continue
			}
			fresh.EnabledSources++
			if src.LastFetchedAt != nil && !src.LastFetchedAt.IsZero() && (fresh.LastCheckedAt == nil || src.LastFetchedAt.After(*fresh.LastCheckedAt)) {
				t := *src.LastFetchedAt
				fresh.LastCheckedAt = &t
			}
			if src.LastError != "" {
				fresh.FailedSources = append(fresh.FailedSources, src.Name)
			}
		}
		board.Freshness = fresh
		EnrichDailyBoardsFollowUp(db, dailyBoards, w.Scope())
		board.DailyBoards = dailyBoards
		board.PersistentTopics = curation.ComputePersistentTopics(dailyBoards, livePicks, today, board.States, results, curation.DefaultPersistentMinDays)
	}
	return board, nil
}

// Ignore clock-only score decay unless it changes the actual ordering.
func sameTopic(a, b curation.TopicSample) bool {
	return a.CrossScore == b.CrossScore && a.Accelerating == b.Accelerating && a.Momentum == b.Momentum && a.Title == b.Title && a.Engagement == b.Engagement && a.Boost == b.Boost && a.Quality == b.Quality && a.Sources == b.Sources && slices.Equal(a.IDs, b.IDs)
}

// RankObserved is shared by the board and AI selection. It never writes a snapshot.
func RankObserved(db *sqlite.Database, items []sqlite.ScrapedItemWithAI, now time.Time, brief curation.Brief) ([]curation.TopicSample, error) {
	groups := baseRank(items, now, brief)
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	history, err := db.Observations(ids, now.Add(-30*time.Hour))
	if err != nil {
		return nil, err
	}
	applyGrowth(groups, items, history, now)
	return groups, nil
}
func Rank(items []sqlite.ScrapedItemWithAI, now time.Time) []curation.TopicSample {
	return rank(items, now, curation.Brief{})
}
func rank(items []sqlite.ScrapedItemWithAI, now time.Time, brief curation.Brief) []curation.TopicSample {
	groups := baseRank(items, now, brief)
	applyGrowth(groups, items, nil, now)
	return groups
}
func baseRank(items []sqlite.ScrapedItemWithAI, now time.Time, brief curation.Brief) []curation.TopicSample {
	var groups []curation.TopicSample
	scores := activity(items)
	for _, group := range appcur.ClusterItems(items) {
		g := curation.TopicSample{Title: group.Primary.Title}
		sources := map[string]bool{}
		independent := map[string]bool{}
		var unique evidenceSet
		var earliestFetch time.Time
		for _, it := range append([]sqlite.ScrapedItemWithAI{group.Primary}, group.Related...) {
			g.IDs = append(g.IDs, it.ID)
			g.Engagement = max(g.Engagement, scores[it.ID])
			m := curation.ReadMetrics(it.Metadata, it.URL)
			if brief.Matches(m.Author) {
				g.Boost = 12
			}
			key := it.SourceID
			if key == "" {
				key = it.OriginSource
			}
			// Distinguish independent voices even inside a shared timeline source (e.g. X home).
			voiceKey := key
			if a := fingerprint(m.Author); a != "" {
				voiceKey = m.Platform + ":" + a
			}
			if key != "" {
				sources[key] = true
			}
			if voiceKey != "" && unique.accept(it, m.Author) {
				independent[voiceKey] = true
			}
			// AI quality acts as a light noise-floor tiebreaker (0-12) so viral social
			// posts with high engagement/discussion aren't buried by academic rubrics.
			g.Quality = max(g.Quality, min(10, it.QualityScore)*12/10)
			stamp := it.FetchedAt
			if !stamp.IsZero() && (earliestFetch.IsZero() || stamp.Before(earliestFetch)) {
				earliestFetch = stamp
			}
			if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
				stamp = *it.PublishedAt
				if !stamp.After(now) && (g.FirstPublished.IsZero() || stamp.Before(g.FirstPublished)) {
					g.FirstPublished = stamp
				}
				if stamp.After(now) {
					stamp = it.FetchedAt
				}
			}
			if stamp.After(g.Latest) {
				g.Latest = stamp
			}
		}
		g.Sources = max(len(sources), len(independent))
		g.Estimated = g.FirstPublished.IsZero()
		if g.Estimated {
			g.FirstPublished = earliestFetch
		}
		g.Recency = freshness(g.FirstPublished, now, g.Estimated)
		// Single voice gets 4 pts; each additional independent voice/source adds +9 (capped at 40).
		if n := len(independent); n > 0 {
			g.SourceScore = min(40, 4+(n-1)*9)
		}
		g.Score = g.SourceScore + g.Quality + g.Recency + g.Boost + g.Engagement
		groups = append(groups, g)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Score == groups[j].Score {
			return groups[i].Latest.After(groups[j].Latest)
		}
		return groups[i].Score > groups[j].Score
	})
	for i := range groups {
		groups[i].Rank = i + 1
	}
	return groups
}

// Compare a post only to others from its own platform with the same metric.
// Social heat carries up to 25 pts so viral/high-engagement posts surface even
// when an academic AI quality rubric scores them modestly.
func activity(items []sqlite.ScrapedItemWithAI) map[int64]int {
	samples := map[string][]int{}
	values := map[int64]int{}
	platform := map[int64]string{}
	for _, it := range items {
		m := curation.ReadMetrics(it.Metadata, it.URL)
		value := m.Views
		switch m.Platform {
		case "X":
			if value <= 0 && m.Likes > 0 {
				value = m.Likes * 20
			}
		case "小红书":
			value = m.Saves
			if value <= 0 {
				value = m.Likes
			}
		case "Reddit":
			value = m.Score
		case "Web":
			continue
		}
		if value <= 0 {
			continue
		}
		samples[m.Platform] = append(samples[m.Platform], value)
		values[it.ID] = value
		platform[it.ID] = m.Platform
	}
	for _, list := range samples {
		sort.Ints(list)
	}
	result := map[int64]int{}
	for id, v := range values {
		list := samples[platform[id]]
		if len(list) >= 5 {
			result[id] = 25 * sort.SearchInts(list, v) / (len(list) - 1)
		} else if len(list) >= 2 {
			// Small cohorts still reward clear standout posts, capped at 15 pts.
			result[id] = 15 * sort.SearchInts(list, v) / (len(list) - 1)
		}
	}
	return result
}
