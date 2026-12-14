package curation

import (
	"regexp"
	"strings"
)

// productVersion accepts a release verb (or punctuation) between the product
// name and its version, so Chinese headlines like "DeepSeek 发布 V4.1" and
// English "DeepSeek-V4.1" produce the same identity.
var productVersion = regexp.MustCompile(`(?i)\b(claude(?:[- ](?:opus|sonnet|haiku|code))?|gpt|qwen|deepseek|gemini|llama|cursor|codex|flux|grok|veo|sora|mistral|windsurf|cline|runway|kling|midjourney|perplexity|notebooklm|manus|devin|copilot)(?:\s*(?:正式)?(?:发布|开源|上线|推出|官宣))?[\s-]*v?([0-9]+(?:\.[0-9]+)*(?:[a-z]+)?)(?:[\s-](pro|mini|flash|lite|max|turbo|opus|sonnet|haiku|preview|nano|ultra))?\b`)
var releaseVerb = regexp.MustCompile(`(?i)\b(releases?|launches|announces|released|launched|introducing|debuts|announced|is here|is live|now live|now available|available now|out now|has arrived)\b|正式发布|上线|推出|发布|官宣`)
var otherEvent = regexp.MustCompile(`(?i)\b(price|pricing|leak|rumor|review|benchmark|vs|comparison|tutorial|delay|coming|soon|might|will|may|not|fake|api)\b|传闻|即将|或将|未发布|预告|价格|降价|对比|教程|实测|评测|跑分|泄露|辟谣|[?？]`)

// Join only multilingual release headlines with a shared versioned product.
// Do not infer event identity from a brand alone.
func releaseKey(title string) string {
	if !releaseVerb.MatchString(title) || otherEvent.MatchString(title) {
		return ""
	}
	matches := productVersion.FindAllStringSubmatch(title, -1)
	keys := map[string]bool{}
	for _, m := range matches {
		name := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(m[1]))
		key := name + ":" + strings.ToLower(m[2])
		if m[3] != "" {
			key += ":" + strings.ToLower(m[3])
		}
		keys[key] = true
	}
	// Ambiguous headlines that mention several versions are not a reliable
	// event identity; fall back to title similarity instead.
	if len(keys) != 1 {
		return ""
	}
	for k := range keys {
		return k
	}
	return ""
}
