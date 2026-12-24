package workspace

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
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
	clustered := 0
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	todayAdded := 0
	var lastAdded *time.Time
	for _, it := range board.Items {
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
	current.GroupCount = len(current.Groups)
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
		board.Runs[0].GroupCount = len(current.Groups)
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
	// Keep the response small: only the current snapshot needs full topic
	// fields; the previous one keeps comparison fields and older history rows
	// just need titles + GroupCount for the run list.
	for i := 1; i < len(board.Runs); i++ {
		board.Runs[i] = curation.TrimSnapshotForDisplay(board.Runs[i], i == 1)
	}
	return board, nil
}

// Ignore clock-only score decay unless it changes the actual ordering.
func sameTopic(a, b curation.TopicSample) bool {
	return a.CrossScore == b.CrossScore && a.Accelerating == b.Accelerating && a.Momentum == b.Momentum && a.Title == b.Title && a.Engagement == b.Engagement && a.Velocity == b.Velocity && a.Boost == b.Boost && a.Quality == b.Quality && a.Sources == b.Sources && slices.Equal(a.IDs, b.IDs)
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
	applyGrowthWeighted(groups, items, history, now, brief.Scoring())
	return groups, nil
}
func Rank(items []sqlite.ScrapedItemWithAI, now time.Time) []curation.TopicSample {
	return rank(items, now, curation.Brief{})
}
func rank(items []sqlite.ScrapedItemWithAI, now time.Time, brief curation.Brief) []curation.TopicSample {
	groups := baseRank(items, now, brief)
	applyGrowthWeighted(groups, items, nil, now, brief.Scoring())
	return groups
}

// qualityPoints maps a raw 0-10 AI quality score onto a 0-24 ranking scale.
// Low-substance posts (1-4) stay sharply penalized so editorial depth from
// RSS/blogs and X competes fairly with raw social engagement counters.
// Unscored items (0) contribute 0 so unanalysed queues neither crowd out scored
// picks nor break weight-scaling invariants.
func qualityPoints(raw int) int {
	switch {
	case raw <= 1:
		return 0
	case raw == 2:
		return 2
	case raw == 3:
		return 4
	case raw == 4:
		return 6
	case raw == 5:
		return 10
	case raw == 6:
		return 13
	case raw == 7:
		return 16
	case raw == 8:
		return 19
	case raw == 9:
		return 22
	default:
		return 24
	}
}

// heatQualityScale dampens engagement/velocity/momentum for items already
// graded low-quality by AI (e.g. viral clickbait or low-substance rants).
func heatQualityScale(raw int) float64 {
	switch {
	case raw >= 1 && raw <= 2:
		return 0.25
	case raw >= 3 && raw <= 4:
		return 0.5
	default:
		return 1.0
	}
}

var noiseTitlePatterns = []string{
	"megathread",
	"mega thread",
	"show us what you've created",
	"show us what you created",
	"show us what you've built",
	"show us what you built",
	"what are you working on",
	"weekly discussion",
	"daily discussion",
	"monthly discussion",
	"weekly thread",
	"daily thread",
	"monthly thread",
	"self-promo",
	"self promo",
	"self-promotion",
	"self promotion",
	"simple questions",
	"beginner questions",
	"moronic monday",
	"free talk",
	"who is hiring",
	"who wants to be hired",
	"hiring thread",
	"share your projects",
	"sunday showcase",
	"friday showcase",
	"每周征帖",
	"每周讨论",
	"日常水贴",
}

func isNoisePost(it sqlite.ScrapedItemWithAI) bool {
	title := strings.ToLower(strings.TrimSpace(it.Title))
	for _, pat := range noiseTitlePatterns {
		if strings.Contains(title, pat) {
			return true
		}
	}
	flags := strings.ToLower(it.RuleFlags)
	if strings.Contains(flags, "spam") || strings.Contains(flags, "megathread") {
		return true
	}
	return false
}

func baseRank(items []sqlite.ScrapedItemWithAI, now time.Time, brief curation.Brief) []curation.TopicSample {
	weights := brief.Scoring()
	var groups []curation.TopicSample
	scores := activity(items)
	velocities := velocityScores(items, now)
	for _, group := range appcur.ClusterItems(items) {
		primaryMeta := curation.ReadMetrics(group.Primary.Metadata, group.Primary.URL)
		g := curation.TopicSample{
			Title:           group.Primary.Title,
			PrimaryPlatform: primaryMeta.Platform,
		}
		sources := map[string]bool{}
		independent := map[string]bool{}
		var unique evidenceSet
		var earliestFetch time.Time
		allNoise := true
		for _, it := range append([]sqlite.ScrapedItemWithAI{group.Primary}, group.Related...) {
			g.IDs = append(g.IDs, it.ID)
			noise := isNoisePost(it)
			if !noise {
				allNoise = false
			}
			m := curation.ReadMetrics(it.Metadata, it.URL)
			if !noise {
				qScale := heatQualityScale(it.QualityScore)
				eng := int(math.Round(float64(scores[it.ID]*10/25) * qScale))
				vel := int(math.Round(float64(velocities[it.ID]) * qScale))
				g.Engagement = max(g.Engagement, eng)
				g.Velocity = max(g.Velocity, vel)
			}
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
			g.RawQuality = max(g.RawQuality, min(10, it.QualityScore))
			g.Quality = max(g.Quality, qualityPoints(it.QualityScore))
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
		g.Noise = allNoise
		g.IndependentSources = len(independent)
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
		g.Score = scalePoints(g.SourceScore, weights.Sources) +
			scalePoints(g.Quality, weights.Quality) +
			scalePoints(g.Recency, weights.Freshness) +
			g.Boost +
			scalePoints(g.Engagement+g.Velocity, weights.Heat)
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

func activity(items []sqlite.ScrapedItemWithAI) map[int64]int {
	type cohort struct {
		platform string
		metric   int
	}
	type signals [7]int
	samples := map[cohort][]int{}
	values := map[int64]signals{}
	platforms := map[int64]string{}
	for _, it := range items {
		metrics := curation.ReadMetrics(it.Metadata, it.URL)
		if metrics.Platform == "Web" {
			continue
		}
		counts := signals{metrics.Views, metrics.Likes, metrics.Replies, metrics.Saves, metrics.Shares + metrics.Quotes, 0, metrics.Score}
		for index := 0; index < 5; index++ {
			if counts[index] == 0 && metrics.Known&(1<<index) == 0 {
				counts[index] = -1
			}
		}
		counts[5] = -1
		if metrics.Views > 0 && counts[1] >= 0 {
			counts[5] = metrics.Likes * 1000000 / (metrics.Views + 1000)
		}
		values[it.ID] = counts
		platforms[it.ID] = metrics.Platform
		for index, value := range counts {
			if value >= 0 {
				key := cohort{metrics.Platform, index}
				samples[key] = append(samples[key], value)
			}
		}
	}
	for _, list := range samples {
		sort.Ints(list)
	}
	result := map[int64]int{}
	for id, counts := range values {
		platform := platforms[id]
		weights := signals{25, 25, 15, 10, 10, 15, 0}
		switch platform {
		case "小红书":
			weights = signals{15, 20, 15, 25, 15, 10, 0}
		case "Reddit":
			// Balance upvotes and comments so discussion matters without
			// letting ratio'd ragebait or weekly megathreads dominate.
			weights = signals{0, 0, 40, 0, 0, 0, 60}
		}
		total, points := 0, 0
		for index, value := range counts {
			list := samples[cohort{platform, index}]
			if value < 0 || len(list) < 2 || weights[index] == 0 || list[0] == list[len(list)-1] {
				continue
			}
			limit := 25
			if len(list) < 5 {
				limit = 15
			}
			points += weights[index] * limit * sort.SearchInts(list, value) / (len(list) - 1)
			total += weights[index]
		}
		if total > 0 {
			result[id] = points / total
		}
	}
	return result
}
