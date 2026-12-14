package workspace

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

// TestBacktestRealData is an opt-in research harness. It reconstructs historic
// candidate pools from the local Grabby database, ranks each pool with the
// production formula, and measures whether higher scores actually predicted
// stronger post-cutoff view growth.
//
//	GRABBY_BACKTEST_DB=.../grabby.db go test ./internal/application/workspace -run TestBacktestRealData -v
func TestBacktestRealData(t *testing.T) {
	path := os.Getenv("GRABBY_BACKTEST_DB")
	if path == "" {
		t.Skip("set GRABBY_BACKTEST_DB to run the backtest")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	items := loadBacktestItems(t, db)
	obs := loadBacktestObservations(t, db)
	t.Logf("loaded %d items and %d observation series", len(items), len(obs))

	platforms := make(map[int64]string, len(items))
	for _, it := range items {
		platforms[it.ID] = curation.ReadMetrics(it.Metadata, it.URL).Platform
	}

	start := time.Date(2026, 12, 13, 16, 0, 0, 0, time.Local)
	end := time.Date(2026, 12, 14, 18, 0, 0, 0, time.Local)

	type sample struct {
		g        curation.TopicSample
		views    float64 // log1p absolute views at cutoff
		future   float64 // relative views/hour after cutoff
		futureAb float64 // absolute views/hour after cutoff
		ageH     float64
		saveRat  float64
		discRat  float64
	}
	var all []sample
	poolSizes := []int{}

	for cutoff := start; !cutoff.After(end); cutoff = cutoff.Add(3 * time.Hour) {
		var pool []sqlite.ScrapedItemWithAI
		hist := map[int64][]curation.Observation{}
		for _, it := range items {
			if it.FetchedAt.After(cutoff) || it.FetchedAt.Before(cutoff.Add(-36*time.Hour)) {
				continue
			}
			scored := it.ScrapedItemWithAI
			// Avoid look-ahead: replace the latest metadata counters with the
			// newest observation available at the cutoff.
			if series := obs[it.ID]; len(series) > 0 {
				for _, o := range series {
					if !o.At.After(cutoff) {
						raw, _ := json.Marshal(o.Metrics)
						scored.Metadata = string(raw)
						hist[it.ID] = append(hist[it.ID], o)
					}
				}
			}
			pool = append(pool, scored)
		}
		if len(pool) == 0 {
			continue
		}
		sort.SliceStable(pool, func(i, j int) bool {
			a, b := pool[i], pool[j]
			at, bt := a.FetchedAt, b.FetchedAt
			if a.PublishedAt != nil {
				at = *a.PublishedAt
			}
			if b.PublishedAt != nil {
				bt = *b.PublishedAt
			}
			return at.After(bt)
		})
		if len(pool) > curation.DefaultWorkspaceCandidateLimit {
			pool = pool[:curation.DefaultWorkspaceCandidateLimit]
		}
		poolSizes = append(poolSizes, len(pool))
		observedInPool := 0
		for _, it := range pool {
			if len(obs[it.ID]) > 0 {
				observedInPool++
			}
		}

		groups := baseRank(pool, cutoff, curation.Brief{})
		applyGrowth(groups, pool, hist, cutoff)
		groupsWithObs := 0

		for _, g := range groups {
			hasObs := false
			for _, id := range g.IDs {
				if len(obs[id]) > 0 {
					hasObs = true
					break
				}
			}
			if hasObs {
				groupsWithObs++
			}
			var future, futureAb, view, age, saves, disc float64
			measured := false
			for _, id := range g.IDs {
				series := obs[id]
				var before, after *curation.Observation
				for i := range series {
					if series[i].At.After(cutoff) {
						after = &series[i]
					} else if before == nil {
						before = &series[i]
					}
				}
				if before == nil || after == nil {
					continue
				}
				v0, _ := counter(before.Metrics, platforms[id])
				v1, _ := counter(after.Metrics, platforms[id])
				if v0 <= 0 || v1 < v0 {
					continue
				}
				hours := after.At.Sub(before.At).Hours()
				if hours < 0.5 || hours > 12 {
					continue
				}
				measured = true
				if r := float64(v1-v0) / float64(v0) / hours; r > future {
					future = r
				}
				if a := float64(v1-v0) / hours; a > futureAb {
					futureAb = a
				}
				if v := math.Log1p(float64(v0)); v > view {
					view = v
				}
				if before.Metrics.Views > 0 {
					saves = math.Max(saves, float64(before.Metrics.Saves)/float64(before.Metrics.Views))
					disc = math.Max(disc, float64(before.Metrics.Replies+before.Metrics.Quotes)/float64(before.Metrics.Views))
				}
			}
			if !measured {
				continue
			}
			first := g.FirstPublished
			if first.IsZero() {
				first = cutoff
			}
			age = cutoff.Sub(first).Hours()
			if age < 0 {
				age = 0
			}
			all = append(all, sample{g: g, views: view, future: future, futureAb: futureAb, ageH: age, saveRat: saves, discRat: disc})
		}
		t.Logf("cutoff %s pool=%d observed=%d groups=%d groupsWithObs=%d", cutoff.Format("01-02 15:04"), len(pool), observedInPool, len(groups), groupsWithObs)
	}
	t.Logf("evaluated %d group observations across %d cutoffs (pool sizes %v)", len(all), len(poolSizes), poolSizes)
	if len(all) < 20 {
		t.Fatalf("too few samples: %d", len(all))
	}

	// The same story reappears at every cutoff. Keep only its first measured
	// appearance so the correlations are not inflated by resampling.
	seen := map[string]bool{}
	unique := all[:0]
	for _, s := range all {
		ids := append([]int64(nil), s.g.IDs...)
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		var key strings.Builder
		for _, id := range ids {
			fmt.Fprintf(&key, "%d,", id)
		}
		if seen[key.String()] {
			continue
		}
		seen[key.String()] = true
		unique = append(unique, s)
	}
	all = unique
	t.Logf("unique stories: %d", len(all))
	if len(all) < 10 {
		t.Fatalf("too few unique stories: %d", len(all))
	}
	type named struct {
		name string
		vals []float64
	}
	feats := []named{
		{name: "score(current)"},
		{name: "source"},
		{name: "quality"},
		{name: "recency"},
		{name: "engagement"},
		{name: "velocity"},
		{name: "cross"},
		{name: "momentum"},
		{name: "absViews(log)"},
		{name: "saveRatio"},
		{name: "discussionRatio"},
		{name: "ageHours(-)"},
		{name: "viewsPerHour(log)"},
		{name: "fresh6"},
		{name: "fresh8"},
		{name: "fresh18"},
	}
	for _, s := range all {
		rawViews := math.Exp(s.views) - 1
		vph := rawViews / math.Max(s.ageH, 0.5)
		feats[0].vals = append(feats[0].vals, float64(s.g.Score))
		feats[1].vals = append(feats[1].vals, float64(s.g.SourceScore))
		feats[2].vals = append(feats[2].vals, float64(s.g.Quality))
		feats[3].vals = append(feats[3].vals, float64(s.g.Recency))
		feats[4].vals = append(feats[4].vals, float64(s.g.Engagement))
		feats[5].vals = append(feats[5].vals, float64(s.g.Velocity))
		feats[6].vals = append(feats[6].vals, float64(s.g.CrossScore))
		feats[7].vals = append(feats[7].vals, float64(s.g.Momentum))
		feats[8].vals = append(feats[8].vals, s.views)
		feats[9].vals = append(feats[9].vals, s.saveRat)
		feats[10].vals = append(feats[10].vals, s.discRat)
		feats[11].vals = append(feats[11].vals, -s.ageH)
		feats[12].vals = append(feats[12].vals, math.Log1p(vph))
		feats[13].vals = append(feats[13].vals, 24*math.Exp2(-s.ageH/6))
		feats[14].vals = append(feats[14].vals, 24*math.Exp2(-s.ageH/8))
		feats[15].vals = append(feats[15].vals, 24*math.Exp2(-s.ageH/18))
	}
	if os.Getenv("GRABBY_BACKTEST_DUMP") != "" {
		for _, s := range all {
			t.Logf("row future=%.3f abs=%.0f views=%.1f src=%d q=%d r=%d e=%d x=%d m=%d age=%.0fh | %s", s.future, s.futureAb, s.views, s.g.SourceScore, s.g.Quality, s.g.Recency, s.g.Engagement, s.g.CrossScore, s.g.Momentum, s.ageH, truncate(s.g.Title, 60))
		}
	}
	outcomes := []struct {
		name string
		get  func(sample) float64
	}{
		{"relative-growth", func(s sample) float64 { return s.future }},
		{"absolute-views/hour", func(s sample) float64 { return s.futureAb }},
	}
	for _, oc := range outcomes {
		outcome := make([]float64, len(all))
		for i, s := range all {
			outcome[i] = oc.get(s)
		}
		sortedVals := append([]float64(nil), outcome...)
		sort.Float64s(sortedVals)
		breakout := sortedVals[len(sortedVals)*3/4]
		labels := make([]bool, len(all))
		for i := range all {
			labels[i] = outcome[i] >= breakout
		}
		t.Logf("=== outcome %s (breakout threshold %.4f)", oc.name, breakout)
		for _, f := range feats {
			t.Logf("feature %-17s spearman=%+.3f auc=%.3f", f.name, spearman(f.vals, outcome), auc(f.vals, labels))
		}
		// Score lift: compare the top quartile by current score with the rest.
		idx := make([]int, len(all))
		for i := range idx {
			idx[i] = i
		}
		sort.SliceStable(idx, func(a, b int) bool { return all[idx[a]].g.Score > all[idx[b]].g.Score })
		var top, rest float64
		cut := len(idx) / 4
		if cut < 1 {
			cut = 1
		}
		for _, i := range idx[:cut] {
			top += outcome[i]
		}
		for _, i := range idx[cut:] {
			rest += outcome[i]
		}
		t.Logf("top25%% by current score: mean=%.4f rest=%.4f", top/float64(cut), rest/float64(len(idx)-cut))
		for _, p := range presets {
			vals := make([]float64, len(all))
			for i, s := range all {
				vals[i] = p.src*float64(s.g.SourceScore) + p.qual*float64(s.g.Quality) +
					p.rec*float64(s.g.Recency) + p.eng*float64(s.g.Engagement) +
					p.vel*float64(s.g.Velocity) + p.cr*float64(s.g.CrossScore) +
					p.mom*float64(s.g.Momentum)
			}
			t.Logf("preset %-30s spearman=%+.3f auc=%.3f", p.name, spearman(vals, outcome), auc(vals, labels))
		}
	}
}

type weightPreset struct {
	name                              string
	src, qual, rec, eng, vel, cr, mom float64
}

var presets = []weightPreset{
	{"old(1,1,1,1,0,1,1)", 1, 1, 1, 1, 0, 1, 1},
	{"v2(src,rec,eng,vel,mom)", 1, .3, 1, 1, 1, 1, 1},
	{"v2-noQuality", 1, 0, 1, 1, 1, 1, 1},
	{"v2-velocityHeavy", 1, 0, .7, .7, 1.6, 1, 1},
	{"v2-freshHeavy", .7, 0, 1.5, .7, 1, .7, 1},
	{"recencyOnly", 0, 0, 1, 0, 0, 0, 0},
	{"velocityOnly", 0, 0, 0, 0, 1, 0, 0},
	{"engOnly", 0, 0, 0, 1, 0, 0, 0},
	{"recency+velocity", 0, 0, 1, 0, 1, 0, 0},
	{"balancedA(1,2,.5,1,1,1)", 1, 0, 2, .5, 1, 1, 1},
	{"balancedB(1,1.5,.7,1.2,1,1)", 1, 0, 1.5, .7, 1.2, 1, 1},
	{"fresh3(.5,3,.3,.8,.5,1)", .5, 0, 3, .3, .8, .5, 1},
	{"fresh2(.5,2,.5,.8,.5,1)", .5, 0, 2, .5, .8, .5, 1},
}

type btItem struct {
	sqlite.ScrapedItemWithAI
}

func loadBacktestItems(t *testing.T, db *sql.DB) []btItem {
	t.Helper()
	rows, err := db.Query(`
SELECT i.id,i.source_id,i.origin_source,i.title,i.url,i.summary,i.category,i.published_at,i.fetched_at,i.metadata,
       COALESCE(a.quality_score,0),COALESCE(a.relevance_score,0),COALESCE(a.rule_flags,'')
FROM scraped_items i LEFT JOIN ai_analyses a ON a.item_id=i.id
WHERE COALESCE(i.muted,0)=0 AND i.fetched_at >= '2026-12-11' AND i.fetched_at <= '2026-12-15'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []btItem
	for rows.Next() {
		var it ctRow
		if err := rows.Scan(&it.id, &it.sourceID, &it.origin, &it.title, &it.url, &it.summary, &it.category, &it.publishedAt, &it.fetchedAt, &it.metadata, &it.quality, &it.relevance, &it.flags); err != nil {
			t.Fatal(err)
		}
		x := sqlite.ScrapedItemWithAI{
			ScrapedItem: sqlite.ScrapedItem{
				ID: it.id, SourceID: it.sourceID, OriginSource: it.origin, Title: it.title,
				URL: it.url, Summary: it.summary, Category: it.category, FetchedAt: it.fetchedAt,
				Metadata: it.metadata,
			},
			QualityScore: it.quality, RelevanceScore: it.relevance, RuleFlags: it.flags,
		}
		if it.publishedAt.Valid {
			p := it.publishedAt.Time
			x.PublishedAt = &p
		}
		out = append(out, btItem{x})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

type ctRow struct {
	id                  int64
	sourceID, origin    string
	title, url, summary string
	category            string
	publishedAt         sql.NullTime
	fetchedAt           time.Time
	metadata            string
	quality, relevance  int
	flags               string
}

func loadBacktestObservations(t *testing.T, db *sql.DB) map[int64][]curation.Observation {
	t.Helper()
	rows, err := db.Query(`SELECT item_id,stamp,counters FROM item_observations WHERE stamp >= ? ORDER BY item_id,stamp DESC`,
		time.Date(2026, 12, 11, 0, 0, 0, 0, time.Local).Unix())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int64][]curation.Observation{}
	for rows.Next() {
		var id, stamp int64
		var raw string
		if err := rows.Scan(&id, &stamp, &raw); err != nil {
			t.Fatal(err)
		}
		var m curation.Metrics
		if json.Unmarshal([]byte(curation.PublicMetrics(raw)), &m) != nil {
			continue
		}
		out[id] = append(out[id], curation.Observation{At: time.Unix(stamp, 0).In(time.Local), Metrics: m})
	}
	return out
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func auc(v []float64, label []bool) float64 {
	r := ranks(v)
	var pos, neg int
	var sum float64
	for i := range v {
		if label[i] {
			pos++
			sum += r[i]
		} else {
			neg++
		}
	}
	if pos == 0 || neg == 0 {
		return 0.5
	}
	return (sum - float64(pos*(pos+1))/2) / float64(pos*neg)
}

func spearman(a, b []float64) float64 {
	if len(a) != len(b) || len(a) < 3 {
		return 0
	}
	ra, rb := ranks(a), ranks(b)
	var n float64 = float64(len(a))
	var d2 float64
	for i := range ra {
		d := ra[i] - rb[i]
		d2 += d * d
	}
	return 1 - 6*d2/(n*(n*n-1))
}

func ranks(v []float64) []float64 {
	idx := make([]int, len(v))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return v[idx[i]] < v[idx[j]] })
	out := make([]float64, len(v))
	for pos := 0; pos < len(idx); {
		end := pos + 1
		for end < len(idx) && v[idx[end]] == v[idx[pos]] {
			end++
		}
		rank := float64(pos+end+1) / 2
		for k := pos; k < end; k++ {
			out[idx[k]] = rank
		}
		pos = end
	}
	return out
}

// TestDumpBoard prints the live board ranking reconstructed from the local DB
// at a fixed cutoff. Opt-in, for eyeballing rank changes after formula edits.
func TestDumpBoard(t *testing.T) {
	path := os.Getenv("GRABBY_BACKTEST_DB")
	if path == "" {
		t.Skip("set GRABBY_BACKTEST_DB to run")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items := loadBacktestItems(t, db)
	obs := loadBacktestObservations(t, db)
	cutoff := time.Date(2026, 12, 14, 22, 0, 0, 0, time.Local)
	var pool []sqlite.ScrapedItemWithAI
	hist := map[int64][]curation.Observation{}
	for _, it := range items {
		if it.FetchedAt.After(cutoff) || it.FetchedAt.Before(cutoff.Add(-36*time.Hour)) {
			continue
		}
		scored := it.ScrapedItemWithAI
		for _, o := range obs[it.ID] {
			if !o.At.After(cutoff) {
				raw, _ := json.Marshal(o.Metrics)
				scored.Metadata = string(raw)
				hist[it.ID] = append(hist[it.ID], o)
			}
		}
		pool = append(pool, scored)
	}
	sort.SliceStable(pool, func(i, j int) bool {
		a, b := pool[i], pool[j]
		at, bt := a.FetchedAt, b.FetchedAt
		if a.PublishedAt != nil {
			at = *a.PublishedAt
		}
		if b.PublishedAt != nil {
			bt = *b.PublishedAt
		}
		return at.After(bt)
	})
	if len(pool) > 500 {
		pool = pool[:500]
	}
	groups := baseRank(pool, cutoff, curation.Brief{})
	applyGrowth(groups, pool, hist, cutoff)
	if os.Getenv("GRABBY_DUMP_CLUSTERS") != "" {
		titles := map[int64]string{}
		for _, it := range pool {
			titles[it.ID] = it.Title
		}
		for _, g := range groups {
			if len(g.IDs) < 2 {
				continue
			}
			t.Logf("CLUSTER size=%d sources=%d | %s", len(g.IDs), g.Sources, g.Title)
			for _, id := range g.IDs {
				t.Logf("   - %s", truncate(titles[id], 90))
			}
		}
	}
	for i, g := range groups {
		if i >= 12 {
			break
		}
		t.Logf("#%d score=%d src=%d q=%d rec=%d eng=%d vel=%d x=%d mom=%d sources=%d ids=%v | %s", i+1, g.Score, g.SourceScore, g.Quality, g.Recency, g.Engagement, g.Velocity, g.CrossScore, g.Momentum, g.Sources, g.IDs, truncate(g.Title, 70))
	}
}
