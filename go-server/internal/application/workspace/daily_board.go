package workspace

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"

	appcur "go-server/internal/application/curation"
	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

// BuildDailyPicks selects today's recommended picks using the shared pure
// selection rule and assigns stable cross-day TopicIDs by matching against
// recent daily boards.
func BuildDailyPicks(
	groups []curation.TopicSample,
	items []sqlite.ScrapedItemWithAI,
	states map[int64]string,
	results []curation.Result,
	existingBoards []curation.DailyBoard,
	day string,
) []curation.DailyPick {
	byID := make(map[int64]sqlite.ScrapedItemWithAI, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}

	inputs := make([]curation.PickInput, 0, len(groups))
	for _, g := range groups {
		urls := make(map[int64]string, len(g.IDs))
		titles := make(map[int64]string, len(g.IDs))
		pubs := make(map[int64]*time.Time, len(g.IDs))
		status := ""
		for _, id := range g.IDs {
			if it, ok := byID[id]; ok {
				urls[id] = it.URL
				titles[id] = it.Title
				pubs[id] = it.PublishedAt
			}
			if status == "" && states[id] != "" {
				status = states[id]
			}
		}
		inputs = append(inputs, curation.PickInput{
			Sample:     g,
			ItemURLs:   urls,
			Titles:     titles,
			PubTimes:   pubs,
			Status:     status,
			Platform:   g.PrimaryPlatform,
			RawQuality: g.RawQuality,
			Noise:      g.Noise,
		})
	}

	indices := curation.SelectDailyPicks(inputs, results, curation.DefaultDailyPickLimit)
	if len(indices) == 0 {
		return nil
	}

	// Collect recent historical picks (up to 7 days prior, excluding current day)
	// so stable TopicIDs carry across consecutive days.
	var prior []curation.DailyPick
	for _, b := range existingBoards {
		if b.Day == day {
			continue
		}
		if len(prior) >= 50 {
			break
		}
		prior = append(prior, b.Picks...)
	}

	usedTopicIDs := map[string]bool{}
	picks := make([]curation.DailyPick, 0, len(indices))
	for pos, idx := range indices {
		g := groups[idx]
		in := inputs[idx]
		ev := make([]curation.Evidence, 0, len(g.IDs))
		baseline := make(map[int64]curation.Metrics, len(g.IDs))
		eventKey := ""
		parentKey := ""
		for _, id := range g.IDs {
			it, ok := byID[id]
			if !ok {
				continue
			}
			ev = append(ev, curation.Evidence{
				ID:     it.ID,
				Title:  it.Title,
				URL:    it.URL,
				Source: it.OriginSource,
			})
			baseline[it.ID] = curation.ReadMetrics(it.Metadata, it.URL)
			if eventKey == "" && strings.TrimSpace(it.EventKey) != "" {
				eventKey = strings.TrimSpace(strings.ToLower(it.EventKey))
			}
			if parentKey == "" && strings.TrimSpace(it.ParentKey) != "" {
				parentKey = strings.TrimSpace(strings.ToLower(it.ParentKey))
			}
		}

		topicID, basis := matchPriorTopic(g.IDs, ev, eventKey, g.Title, prior, usedTopicIDs)
		if topicID == "" {
			topicID = mintTopicID(day, pos+1, g.Title, g.IDs)
			basis = "new"
		}
		usedTopicIDs[topicID] = true

		picks = append(picks, curation.DailyPick{
			TopicID:            topicID,
			MatchBasis:         basis,
			Rank:               pos + 1,
			Score:              g.Score,
			Title:              g.Title,
			Reason:             summarizePickReason(g),
			Sources:            g.Sources,
			IndependentSources: g.IndependentSources,
			ItemIDs:            slices.Clone(g.IDs),
			EventKey:           eventKey,
			ParentKey:          parentKey,
			Evidence:           ev,
			BaselineMetrics:    baseline,
			Status:             in.Status,
		})
	}
	return picks
}

func matchPriorTopic(
	itemIDs []int64,
	evidence []curation.Evidence,
	eventKey string,
	title string,
	prior []curation.DailyPick,
	used map[string]bool,
) (string, string) {
	idSet := make(map[int64]bool, len(itemIDs))
	for _, id := range itemIDs {
		idSet[id] = true
	}
	urlSet := make(map[string]bool, len(evidence))
	for _, e := range evidence {
		if u := appcur.StoryURL(e.URL); u != "" {
			urlSet[u] = true
		}
	}

	// Priority 1: overlapping item IDs
	for _, p := range prior {
		if p.TopicID == "" || used[p.TopicID] {
			continue
		}
		for _, pid := range p.ItemIDs {
			if idSet[pid] {
				return p.TopicID, "item_id"
			}
		}
	}
	// Priority 2: overlapping normalized canonical story URLs
	for _, p := range prior {
		if p.TopicID == "" || used[p.TopicID] {
			continue
		}
		for _, pe := range p.Evidence {
			if u := appcur.StoryURL(pe.URL); u != "" && urlSet[u] {
				return p.TopicID, "canonical_url"
			}
		}
	}
	// Priority 3: reliable semantic event_key
	if eventKey != "" {
		for _, p := range prior {
			if p.TopicID == "" || used[p.TopicID] {
				continue
			}
			if p.EventKey != "" && strings.EqualFold(p.EventKey, eventKey) {
				return p.TopicID, "event_key"
			}
		}
	}
	// Priority 4: conservative title similarity (entity + action, never single keyword)
	for _, p := range prior {
		if p.TopicID == "" || used[p.TopicID] {
			continue
		}
		if appcur.ConservativeTitleMatch(title, p.Title) {
			return p.TopicID, "title_similarity"
		}
	}
	return "", ""
}

func mintTopicID(day string, rank int, title string, ids []int64) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(title))))
	if len(ids) > 0 {
		_, _ = fmt.Fprintf(h, "|%d", ids[0])
	}
	return fmt.Sprintf("t-%s-%02d-%08x", day, rank, h.Sum32())
}

func summarizePickReason(g curation.TopicSample) string {
	var parts []string
	if g.Accelerating {
		parts = append(parts, "实测加速升温")
	} else if g.Momentum > 0 {
		parts = append(parts, "实测互动升温")
	} else if g.AwaitingSample {
		parts = append(parts, "互动样本不足（仅 1 次采样）")
	} else {
		parts = append(parts, "近期值得看")
	}
	if len(g.RisingPlatforms) > 1 {
		parts = append(parts, fmt.Sprintf("%d 平台升温", len(g.RisingPlatforms)))
	} else if len(g.Platforms) > 1 {
		parts = append(parts, fmt.Sprintf("%d 平台共振", len(g.Platforms)))
	} else if g.Sources > 1 {
		parts = append(parts, fmt.Sprintf("%d 个来源", g.Sources))
	} else {
		parts = append(parts, "单一来源")
	}
	if g.Boost > 0 {
		parts = append(parts, "命中对标账号")
	}
	return strings.Join(parts, " · ")
}

// EnrichDailyBoardsFollowUp attaches next-day / day-3 board presence,
// independent source growth, scope-change warnings, and comparable post-hoc
// counter observations onto each historical daily board.
func EnrichDailyBoardsFollowUp(db *sqlite.Database, boards []curation.DailyBoard, currentScope string) {
	if len(boards) == 0 {
		return
	}
	byDay := make(map[string]curation.DailyBoard, len(boards))
	var allIDs []int64
	seenID := map[int64]bool{}
	var earliest time.Time
	for _, b := range boards {
		byDay[b.Day] = b
		if earliest.IsZero() || (!b.GeneratedAt.IsZero() && b.GeneratedAt.Before(earliest)) {
			earliest = b.GeneratedAt
		}
		for _, p := range b.Picks {
			for _, id := range p.ItemIDs {
				if !seenID[id] {
					seenID[id] = true
					allIDs = append(allIDs, id)
				}
			}
		}
	}
	if earliest.IsZero() {
		earliest = time.Now().Add(-30 * 24 * time.Hour)
	}
	obsMap := map[int64][]curation.Observation{}
	if db != nil && len(allIDs) > 0 {
		if m, err := db.Observations(allIDs, earliest.Add(-time.Hour)); err == nil {
			obsMap = m
		}
	}

	for bi := range boards {
		b := &boards[bi]
		dayTime, err := time.Parse("2006-01-02", b.Day)
		if err != nil {
			continue
		}
		nextDayStr := dayTime.AddDate(0, 0, 1).Format("2006-01-02")
		day3Str := dayTime.AddDate(0, 0, 2).Format("2006-01-02")
		nextBoard, hasNext := byDay[nextDayStr]
		day3Board, hasDay3 := byDay[day3Str]

		for pi := range b.Picks {
			p := &b.Picks[pi]
			fu := &curation.DailyPickFollowUp{
				NextDayDay:  nextDayStr,
				NextDayRank: -1,
				Day3Day:     day3Str,
				Day3Rank:    -1,
			}
			if currentScope != "" && b.Scope != "" && b.Scope != currentScope {
				fu.ScopeChanged = true
			}
			maxSources := p.Sources
			if hasNext {
				fu.NextDayRank = 0
				if nextBoard.Scope != b.Scope {
					fu.ScopeChanged = true
				}
				for _, np := range nextBoard.Picks {
					if np.TopicID == p.TopicID {
						fu.NextDayRank = np.Rank
						if np.Sources > maxSources {
							maxSources = np.Sources
						}
						break
					}
				}
			}
			if hasDay3 {
				fu.Day3Rank = 0
				if day3Board.Scope != b.Scope {
					fu.ScopeChanged = true
				}
				for _, dp := range day3Board.Picks {
					if dp.TopicID == p.TopicID {
						fu.Day3Rank = dp.Rank
						if dp.Sources > maxSources {
							maxSources = dp.Sources
						}
						break
					}
				}
			}
			if maxSources > p.Sources {
				fu.NewIndependentSources = maxSources - p.Sources
			}

			// Comparable counter follow-up for each item in the pick.
			for _, id := range p.ItemIDs {
				baseM, hasBase := p.BaselineMetrics[id]
				if !hasBase || baseM.Platform == "" || baseM.Platform == "Web" {
					continue
				}
				baseVal, metricKey := counter(baseM, baseM.Platform)
				obs := obsMap[id] // ordered DESC by timestamp
				var latestObs *curation.Observation
				for oi := range obs {
					if obs[oi].At.After(b.GeneratedAt) {
						latestObs = &obs[oi]
						break
					}
				}
				cf := curation.CounterFollowUp{
					ItemID:   id,
					Platform: baseM.Platform,
					Metric:   metricKey,
					Baseline: baseVal,
				}
				if latestObs == nil || baseVal <= 0 {
					cf.SampleNote = "no_sample"
				} else {
					latestVal, _ := counter(latestObs.Metrics, baseM.Platform)
					cf.Latest = latestVal
					cf.SampledAt = latestObs.At
					if latestVal > baseVal {
						cf.Delta = latestVal - baseVal
						cf.SampleNote = "growing"
					} else {
						cf.SampleNote = "flat"
					}
				}
				fu.Counters = append(fu.Counters, cf)
			}
			p.FollowUp = fu
		}
	}
}

func scopeLabelFor(w curation.Workspace) string {
	var parts []string
	if len(w.Brief.Groups) > 0 {
		parts = append(parts, strings.Join(w.Brief.Groups, "/"))
	}
	if len(w.Brief.SourceIDs) > 0 {
		parts = append(parts, fmt.Sprintf("+%d 源", len(w.Brief.SourceIDs)))
	}
	if len(parts) == 0 {
		parts = append(parts, "全部订阅")
	}
	if w.Brief.Hours > 0 {
		parts = append(parts, fmt.Sprintf("近%dh", w.Brief.Hours))
	}
	return strings.Join(parts, " · ")
}
