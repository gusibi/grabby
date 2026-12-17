package workspace

import (
	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
	"math"
	"sort"
	"time"
)

func counter(m curation.Metrics, platform string) (int, string) {
	switch platform {
	case "小红书":
		return m.Saves, "saves"
	case "Reddit":
		return m.Score, "score"
	default:
		return m.Views, "views"
	}
}

// Use actual elapsed time, with at most 20% deviation from the target.
// A stale observation or reset counter is not evidence of current growth.
func Rates(id int64, platform string, obs []curation.Observation, now time.Time) []curation.Growth {
	if len(obs) < 2 || platform == "Web" || obs[0].At.After(now) || now.Sub(obs[0].At) > time.Hour {
		return nil
	}
	last, key := counter(obs[0].Metrics, platform)
	if last <= 0 {
		return nil
	}
	var result []curation.Growth
	for _, h := range []int{6, 1, 24} {
		best := float64(h) * 0.2
		var g curation.Growth
		for _, sample := range obs[1:] {
			elapsed := obs[0].At.Sub(sample.At).Hours()
			diff := math.Abs(elapsed - float64(h))
			if diff > best {
				continue
			}
			base, _ := counter(sample.Metrics, platform)
			if base <= 0 || base > last {
				continue
			}
			best = diff
			g = curation.Growth{Hours: h, Elapsed: elapsed, Metric: key, Delta: last - base, ItemID: id}
		}
		if g.Hours > 0 {
			result = append(result, g)
		}
	}
	return result
}
func applyGrowth(groups []curation.TopicSample, items []sqlite.ScrapedItemWithAI, history map[int64][]curation.Observation, now time.Time) {
	applyGrowthWeighted(groups, items, history, now, curation.DefaultScoreWeights())
}

func scalePoints(points int, weight float64) int {
	if points == 0 || weight == 0 {
		return 0
	}
	if weight == 1 {
		return points
	}
	return int(math.Round(float64(points) * weight))
}

func applyGrowthWeighted(groups []curation.TopicSample, items []sqlite.ScrapedItemWithAI, history map[int64][]curation.Observation, now time.Time, weights curation.ScoreWeights) {
	type cohort struct {
		platform string
		hours    int
	}
	samples := map[cohort][]float64{}
	observations := map[int64][]curation.Growth{}
	byID := map[int64]sqlite.ScrapedItemWithAI{}
	platforms := map[int64]string{}
	for _, it := range items {
		byID[it.ID] = it
		p := curation.ReadMetrics(it.Metadata, it.URL).Platform
		platforms[it.ID] = p
		observations[it.ID] = Rates(it.ID, p, history[it.ID], now)
		for _, r := range observations[it.ID] {
			k := cohort{p, r.Hours}
			samples[k] = append(samples[k], float64(r.Delta)/r.Elapsed)
		}
	}
	for _, list := range samples {
		sort.Float64s(list)
	}
	for i := range groups {
		g := &groups[i]
		for _, id := range g.IDs {
			series := observations[id]
			if len(history[id]) == 1 && platforms[id] != "Web" {
				if v, _ := counter(history[id][0].Metrics, platforms[id]); v > 0 {
					g.AwaitingSample = true
				}
			}
			for j, r := range series {
				list := samples[cohort{platforms[id], r.Hours}]
				if r.Delta <= 0 || r.Hours == 24 {
					continue
				}
				if len(list) >= 5 {
					series[j].Points = 20 * sort.SearchFloat64s(list, float64(r.Delta)/r.Elapsed) / (len(list) - 1)
				} else {
					// Sparse cohorts cannot support percentiles. Cap their contribution.
					base, _ := counter(history[id][0].Metrics, platforms[id])
					relative := float64(r.Delta) / float64(max(100, base-r.Delta)) / r.Elapsed
					series[j].Points = min(6, int(20*relative))
				}
			}
			points := recentPoints(series)
			accel := accelerating(series)
			if accel {
				points += 6
			}
			if g.Noise || isNoisePost(byID[id]) {
				points = 0
				accel = false
			} else if scale := heatQualityScale(byID[id].QualityScore); scale < 1 {
				points = int(math.Round(float64(points) * scale))
			}
			if len(g.Growth) == 0 || points > g.Momentum || points == g.Momentum && recentDelta(series) > recentDelta(g.Growth) {
				g.Momentum = points
				g.Growth = series
				g.Accelerating = accel
			}
		}
		platformSignals(g, byID, observations, now)
		g.Score += scalePoints(g.CrossScore, weights.Sources)
		g.Score += scalePoints(g.Momentum, weights.Growth)
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Score > groups[j].Score })
	for i := range groups {
		groups[i].Rank = i + 1
	}
}
