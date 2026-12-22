package curation

import (
	"net/url"
	"regexp"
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
	jaccardThreshold      = 0.56
	containmentThreshold  = 0.75
)

var versionPattern = regexp.MustCompile(`(?i)\bv?([0-9]+(?:\.[0-9]+)+)`)

type clusterSig struct {
	eventKey     string
	release      string
	canonicalURL string
	tokens       map[string]struct{}
	ts           time.Time
}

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

	sigs := make([]clusterSig, len(items))
	for i, it := range items {
		ts := it.FetchedAt
		if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
			ts = *it.PublishedAt
		}
		sigs[i] = clusterSig{
			eventKey:     normalizeEventKey(it.EventKey),
			release:      releaseKey(it.Title),
			canonicalURL: normalizeURLForCluster(it.URL),
			tokens:       tokenizeTitle(it.Title),
			ts:           ts,
		}
	}

	clusters := make([]StoryCluster, 0, len(items))
	// Compare against every member, not only the current primary. Otherwise a
	// long tweet that becomes the primary hides a short RSS headline that the
	// next article would have matched.
	clusterSigs := make([][]clusterSig, 0, len(items))

	for i, it := range items {
		matched := -1
		for cIdx, members := range clusterSigs {
			for _, cs := range members {
				if sameStory(sigs[i], cs) {
					matched = cIdx
					break
				}
			}
			if matched >= 0 {
				break
			}
		}

		if matched < 0 {
			clusters = append(clusters, StoryCluster{Primary: it})
			clusterSigs = append(clusterSigs, []clusterSig{sigs[i]})
			continue
		}

		clusterSigs[matched] = append(clusterSigs[matched], sigs[i])
		if betterPrimary(it, clusters[matched].Primary) {
			oldPrimary := clusters[matched].Primary
			clusters[matched].Primary = it
			clusters[matched].Related = append(clusters[matched].Related, oldPrimary)
		} else {
			clusters[matched].Related = append(clusters[matched].Related, it)
		}
	}

	return clusters
}

// normalizeEventKey treats the AI's "misc:<id>" sentinel as no key. Otherwise
// two unrelated fallback items would look like two conflicting real events and
// block deterministic title/release matching even when their titles match.
func normalizeEventKey(raw string) string {
	k := strings.TrimSpace(strings.ToLower(raw))
	if strings.HasPrefix(k, "misc:") {
		return ""
	}
	return k
}

func sameStory(a, b clusterSig) bool {
	if strings.HasPrefix(a.eventKey, "manual:split:") || strings.HasPrefix(b.eventKey, "manual:split:") {
		// A manually split item stays on its own even if its title matches
		// the original topic.
		return a.eventKey != "" && a.eventKey == b.eventKey
	}
	if a.eventKey != "" && b.eventKey != "" {
		if a.eventKey == b.eventKey {
			// Manual merges intentionally group items regardless of age.
			if strings.HasPrefix(a.eventKey, "manual:merge:") || withinWindow(a.ts, b.ts, semanticClusterWindow) {
				return true
			}
		}
		if a.canonicalURL == "" || a.canonicalURL != b.canonicalURL {
			return false
		}
	}
	if !withinWindow(a.ts, b.ts, clusterWindow) {
		return false
	}
	if a.canonicalURL != "" && a.canonicalURL == b.canonicalURL {
		return true
	}
	if a.release != "" && b.release != "" {
		// Different releases of the same product must never merge by tokens.
		return a.release == b.release
	}
	if titleJaccard(a.tokens, b.tokens) >= jaccardThreshold {
		return true
	}
	// Versioned product titles are often longer or shorter than the source
	// headline (a tweet adds commentary, an RSS title omits the verb).
	// Containment catches these without merging titles that only share a brand,
	// and a shared version token guards against 4.1/4.2 false positives.
	inter, containment := tokenOverlap(a.tokens, b.tokens)
	return inter >= 3 && containment >= containmentThreshold && sharesVersionToken(a.tokens, b.tokens)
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

	// Keep dotted versions intact (v4.1 vs v4.2) instead of letting the word
	// scanner collapse both to "v4".
	for _, m := range versionPattern.FindAllStringSubmatch(title, -1) {
		out["v"+strings.ToLower(m[1])] = struct{}{}
	}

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

// tokenOverlap returns the intersection size and containment (intersection
// divided by the smaller title). Containment handles the common case where a
// tweet title adds commentary to a short source headline.
func tokenOverlap(a, b map[string]struct{}) (int, float64) {
	if len(a) == 0 || len(b) == 0 {
		return 0, 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	small := min(len(a), len(b))
	return inter, float64(inter) / float64(small)
}

func sharesVersionToken(a, b map[string]struct{}) bool {
	for k := range a {
		if !isVersionToken(k) {
			continue
		}
		if _, ok := b[k]; ok {
			return true
		}
	}
	return false
}

func isVersionToken(s string) bool {
	return strings.HasPrefix(s, "v") && strings.Contains(s, ".")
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
	union := len(ta) + len(tb) - inter
	jaccard := float64(inter) / float64(union)
	// A shared version token is strong evidence of the same specific launch.
	if sharesVersionToken(ta, tb) {
		return inter >= 3 && jaccard >= 0.45
	}
	// Without a version/entity anchor, require broader overlap so two
	// similarly-worded headlines about different stories stay separate.
	return inter >= 4 && jaccard >= 0.55
}
