package curation

import (
	"net/url"
	"strings"
	"time"
	"unicode"

	"go-server/internal/domain/item"
)

// StoryCluster groups multiple items covering the same event/story across
// different sources (e.g., official blog + X discussion + Reddit thread).
type StoryCluster struct {
	Primary item.ScrapedItemWithAI   `json:"primary"`
	Related []item.ScrapedItemWithAI `json:"related,omitempty"`
}

const (
	clusterWindow         = 36 * time.Hour
	semanticClusterWindow = 72 * time.Hour
	jaccardThreshold      = 0.48
)

// ClusterItems groups items describing the same story within a 36h window.
// The highest-scoring (or VIP, then newest) item becomes Primary, and the rest
// are attached to Related so the user sees one clean card with expandable
// multi-platform perspectives.
func ClusterItems(items []item.ScrapedItemWithAI) []StoryCluster {
	if len(items) <= 1 {
		out := make([]StoryCluster, len(items))
		for i, it := range items {
			out[i] = StoryCluster{Primary: it}
		}
		return out
	}

	type sig struct {
		eventKey     string
		release      string
		han          bool
		canonicalURL string
		tokens       map[string]struct{}
		ts           time.Time
	}

	sigs := make([]sig, len(items))
	for i, it := range items {
		ts := it.FetchedAt
		if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
			ts = *it.PublishedAt
		}
		sigs[i] = sig{
			eventKey:     strings.TrimSpace(strings.ToLower(it.EventKey)),
			release:      releaseKey(it.Title),
			han:          hasHan(it.Title),
			canonicalURL: normalizeURLForCluster(it.URL),
			tokens:       tokenizeTitle(it.Title),
			ts:           ts,
		}
	}

	clusters := make([]StoryCluster, 0, len(items))
	clusterSigs := make([]sig, 0, len(items))

	for i, it := range items {
		matched := -1
		for cIdx, cs := range clusterSigs {
			if sigs[i].eventKey != "" && cs.eventKey != "" {
				if sigs[i].eventKey == cs.eventKey && withinWindow(sigs[i].ts, cs.ts, semanticClusterWindow) {
					matched = cIdx
					break
				}
				if sigs[i].canonicalURL == "" || sigs[i].canonicalURL != cs.canonicalURL {
					continue
				}
			}
			if !withinWindow(sigs[i].ts, cs.ts, clusterWindow) {
				continue
			}
			if sigs[i].canonicalURL != "" && sigs[i].canonicalURL == cs.canonicalURL {
				matched = cIdx
				break
			}
			if sigs[i].release != "" && cs.release != "" {
				if sigs[i].release != cs.release {
					continue
				}
				if sigs[i].han != cs.han {
					matched = cIdx
					break
				}
			}
			if titleJaccard(sigs[i].tokens, cs.tokens) >= jaccardThreshold {
				matched = cIdx
				break
			}
		}

		if matched < 0 {
			clusters = append(clusters, StoryCluster{Primary: it})
			clusterSigs = append(clusterSigs, sigs[i])
			continue
		}

		if betterPrimary(it, clusters[matched].Primary) {
			oldPrimary := clusters[matched].Primary
			clusters[matched].Primary = it
			clusters[matched].Related = append(clusters[matched].Related, oldPrimary)
			clusterSigs[matched] = sigs[i]
		} else {
			clusters[matched].Related = append(clusters[matched].Related, it)
		}
	}

	return clusters
}

func betterPrimary(cand, cur item.ScrapedItemWithAI) bool {
	candVIP := strings.Contains(cand.RuleFlags, "vip")
	curVIP := strings.Contains(cur.RuleFlags, "vip")
	if candVIP != curVIP {
		return candVIP
	}
	candScore := cand.QualityScore + cand.RelevanceScore
	curScore := cur.QualityScore + cur.RelevanceScore
	if candScore != curScore {
		return candScore > curScore
	}
	return len(cand.Content) > len(cur.Content)
}

func withinWindow(a, b time.Time, maxDiff time.Duration) bool {
	if a.IsZero() || b.IsZero() {
		return true
	}
	diff := a.Sub(b)
	if diff < 0 {
		diff = -diff
	}
	return diff <= maxDiff
}

func normalizeURLForCluster(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(strings.TrimPrefix(u.Host, "www."))
	path := strings.TrimRight(u.Path, "/")
	// Query parameters can identify distinct resources sharing a path
	// (for example YouTube /watch?v=...). Drop tracking parameters only.
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(strings.ToLower(k), "utm_") || k == "fbclid" || k == "gclid" {
			q.Del(k)
		}
	}
	if len(q) > 0 {
		return host + path + "?" + q.Encode()
	}
	return host + path
}

// tokenizeTitle produces normalized word tokens for Latin text and overlapping
// bigrams for CJK text so both English and Chinese titles cluster accurately.
func tokenizeTitle(title string) map[string]struct{} {
	out := map[string]struct{}{}
	var word []rune
	var cjkRun []rune

	flushWord := func() {
		if len(word) >= 2 {
			w := strings.ToLower(string(word))
			if !isStopWord(w) {
				out[w] = struct{}{}
			}
		}
		word = word[:0]
	}
	flushCJK := func() {
		if len(cjkRun) == 1 {
			out[string(cjkRun)] = struct{}{}
		} else {
			for i := 0; i < len(cjkRun)-1; i++ {
				out[string(cjkRun[i:i+2])] = struct{}{}
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range title {
		switch {
		case unicode.Is(unicode.Han, r):
			flushWord()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			word = append(word, unicode.ToLower(r))
		default:
			flushWord()
			flushCJK()
		}
	}
	flushWord()
	flushCJK()
	return out
}

func titleJaccard(a, b map[string]struct{}) float64 {
	if len(a) < 2 || len(b) < 2 {
		return 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	if inter == 0 {
		return 0
	}
	union := len(a) + len(b) - inter
	return float64(inter) / float64(union)
}

func isStopWord(w string) bool {
	switch w {
	case "the", "and", "for", "with", "from", "that", "this", "into", "over", "about", "new", "how", "why", "what":
		return true
	}
	return false
}

// StoryURL returns the same tracking-free identity used by clustering.
func StoryURL(raw string) string { return normalizeURLForCluster(raw) }

// ConservativeTitleMatch decides whether two titles from different days describe
// the same specific event. It requires either a matching specific release key
// (e.g. "gpt-5" / "claude-4") or at least 3 shared meaningful tokens with high
// Jaccard overlap (>= 0.45), so a single shared brand/keyword never merges
// unrelated stories.
func ConservativeTitleMatch(titleA, titleB string) bool {
	if strings.TrimSpace(titleA) == "" || strings.TrimSpace(titleB) == "" {
		return false
	}
	ra, rb := releaseKey(titleA), releaseKey(titleB)
	if ra != "" && rb != "" {
		return ra == rb
	}
	ta, tb := tokenizeTitle(titleA), tokenizeTitle(titleB)
	if len(ta) < 3 || len(tb) < 3 {
		return false
	}
	inter := 0
	for k := range ta {
		if _, ok := tb[k]; ok {
			inter++
		}
	}
	if inter < 3 {
		return false
	}
	union := len(ta) + len(tb) - inter
	return float64(inter)/float64(union) >= 0.45
}
