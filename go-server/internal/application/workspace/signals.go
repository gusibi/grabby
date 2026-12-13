package workspace

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	appcur "go-server/internal/application/curation"
	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

// Use the earliest publication in the cluster. Syndication must not reset the clock.
func freshness(first time.Time, now time.Time, estimated bool) int {
	if first.IsZero() || first.After(now) {
		return 0
	}
	points := int(math.Round(18 * math.Exp2(-now.Sub(first).Hours()/12)))
	if estimated {
		return min(8, points)
	}
	return points
}

func fingerprint(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, v)
}

type evidenceSet struct{ urls, titles, authors map[string]bool }

func (s *evidenceSet) accept(it sqlite.ScrapedItemWithAI, author string) bool {
	if s.urls == nil {
		s.urls = map[string]bool{}
		s.titles = map[string]bool{}
		s.authors = map[string]bool{}
	}
	u, title, a := appcur.StoryURL(it.URL), fingerprint(it.Title), fingerprint(author)
	if (u != "" && s.urls[u]) || (title != "" && s.titles[title]) || (a != "" && s.authors[a]) {
		return false
	}
	s.urls[u], s.titles[title], s.authors[a] = true, true, true
	return true
}

// Count independent recent mentions separately from measured counter growth.
func platformSignals(g *curation.TopicSample, items map[int64]sqlite.ScrapedItemWithAI, series map[int64][]curation.Growth, now time.Time) {
	var seen evidenceSet
	ids := slices.Clone(g.IDs)
	// Prefer the strongest recent observation when copies compete.
	slices.SortStableFunc(ids, func(a, b int64) int { return recentPoints(series[b]) - recentPoints(series[a]) })
	for _, id := range ids {
		it := items[id]
		m := curation.ReadMetrics(it.Metadata, it.URL)
		if m.Platform == "Web" || appcur.StoryURL(it.URL) == "" {
			continue
		}
		at := it.FetchedAt
		if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
			at = *it.PublishedAt
		}
		points := recentPoints(series[id])
		if at.After(now) || (now.Sub(at) > 24*time.Hour && points == 0) || !seen.accept(it, m.Author) {
			continue
		}
		if !slices.Contains(g.Platforms, m.Platform) {
			g.Platforms = append(g.Platforms, m.Platform)
		}
		if points > 0 && !slices.Contains(g.RisingPlatforms, m.Platform) {
			g.RisingPlatforms = append(g.RisingPlatforms, m.Platform)
		}
	}
	slices.Sort(g.Platforms)
	slices.Sort(g.RisingPlatforms)
	g.CrossScore = 6*min(2, max(0, len(g.Platforms)-1)) + 8*min(2, max(0, len(g.RisingPlatforms)-1))
}

func recentPoints(series []curation.Growth) int {
	for _, h := range []int{1, 6} {
		for _, r := range series {
			if r.Hours == h {
				return r.Points
			}
		}
	}
	return 0
}

// Compare the last hour to the preceding part of the six-hour window,
// never to a window that includes the same hour.
func accelerating(series []curation.Growth) bool {
	var short, long curation.Growth
	for _, r := range series {
		switch r.Hours {
		case 1:
			short = r
		case 6:
			long = r
		}
	}
	if short.Points == 0 || short.Delta < 3 || long.Elapsed <= short.Elapsed || long.Delta < short.Delta {
		return false
	}
	return float64(short.Delta)/short.Elapsed >= 2*float64(long.Delta-short.Delta)/(long.Elapsed-short.Elapsed)
}

func recentDelta(series []curation.Growth) int {
	for _, h := range []int{1, 6} {
		for _, r := range series {
			if r.Hours == h {
				return r.Delta
			}
		}
	}
	return 0
}
