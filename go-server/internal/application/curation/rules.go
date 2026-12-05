package curation

import (
	"net/url"
	"regexp"
	"strings"

	domaincur "go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

// EvaluateRules runs all enabled deterministic curation rules against a single
// scraped item. Rules are evaluated in priority order (higher priority first).
func EvaluateRules(rules []domaincur.CurationRule, it item.ScrapedItem) domaincur.RuleEvaluation {
	var res domaincur.RuleEvaluation
	flagSet := map[string]struct{}{}
	tagSet := map[string]struct{}{}

	haystack := strings.ToLower(strings.Join([]string{
		it.Title,
		it.Summary,
		it.OriginSource,
		it.Tags,
	}, " "))
	host := extractHost(it.URL)

	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if !ruleMatches(r, it, haystack, host) {
			continue
		}
		res.MatchedIDs = append(res.MatchedIDs, r.ID)
		action := strings.ToLower(strings.TrimSpace(r.Action))
		switch action {
		case "mute":
			res.Muted = true
			flagSet["muted"] = struct{}{}
		case "vip":
			res.VIP = true
			flagSet["vip"] = struct{}{}
		case "boost":
			res.Boost += 2
			flagSet["boosted"] = struct{}{}
		case "tag":
			if tv := strings.TrimSpace(r.ActionValue); tv != "" {
				tagSet[tv] = struct{}{}
			}
		}
	}

	for f := range flagSet {
		res.Flags = append(res.Flags, f)
	}
	for t := range tagSet {
		res.AddedTags = append(res.AddedTags, t)
	}
	return res
}

func ruleMatches(r domaincur.CurationRule, it item.ScrapedItem, haystack, host string) bool {
	val := strings.TrimSpace(r.MatchValue)
	if val == "" {
		return false
	}
	valLower := strings.ToLower(val)

	switch strings.ToLower(strings.TrimSpace(r.MatchType)) {
	case "source_id":
		return strings.EqualFold(strings.TrimSpace(it.SourceID), val)
	case "keyword":
		return strings.Contains(haystack, valLower)
	case "author":
		return strings.Contains(strings.ToLower(it.OriginSource), valLower) ||
			strings.Contains(strings.ToLower(it.Metadata), valLower)
	case "domain":
		if host == "" {
			return false
		}
		return host == valLower || strings.HasSuffix(host, "."+valLower)
	case "regex":
		re, err := regexp.Compile("(?i)" + val)
		if err != nil {
			return false
		}
		return re.MatchString(it.Title) || re.MatchString(it.Summary) || re.MatchString(it.URL)
	default:
		return false
	}
}

func extractHost(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
}

// MergeTags appends added tags to an existing comma-separated tag list without duplicates.
func MergeTags(existing string, added []string) string {
	if len(added) == 0 {
		return existing
	}
	seen := map[string]struct{}{}
	var out []string
	for _, part := range strings.Split(existing, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		key := strings.ToLower(p)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			out = append(out, p)
		}
	}
	for _, a := range added {
		p := strings.TrimSpace(a)
		if p == "" {
			continue
		}
		key := strings.ToLower(p)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}
