package curation

import (
	"regexp"
	"strings"
	"unicode"
)

var productVersion = regexp.MustCompile(`(?i)\b(claude(?:[- ](?:opus|sonnet|haiku|code))?|gpt|qwen|deepseek|gemini|llama|cursor|codex|flux|grok|veo|sora|mistral|windsurf|cline|runway|kling|midjourney|perplexity|notebooklm|manus|devin|copilot)[- ]?v?([0-9]+(?:\.[0-9]+)*(?:[a-z]+)?)(?:[- ](pro|mini|flash|lite|max|turbo|opus|sonnet|haiku|preview|nano|ultra))?\b`)
var releaseVerb = regexp.MustCompile(`(?i)\b(releases?|launches|announces|released|launched|introducing|debuts|announced)\b|正式发布|上线|推出|发布|官宣`)
var otherEvent = regexp.MustCompile(`(?i)\b(price|pricing|leak|rumor|review|benchmark|vs|comparison|tutorial|delay|coming|soon|might|will|may|not|fake|api)\b|传闻|即将|或将|未发布|预告|价格|降价|对比|教程|实测|评测|跑分|泄露|辟谣|[?？]`)

// Join only multilingual release headlines with a shared versioned product.
// Do not infer event identity from a brand alone.
func releaseKey(title string) string {
	if !releaseVerb.MatchString(title) || otherEvent.MatchString(title) {
		return ""
	}
	matches := productVersion.FindAllStringSubmatch(title, -1)
	if len(matches) != 1 {
		return ""
	}
	m := matches[0]
	name := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(m[1]))
	kind := "release"
	if strings.Contains(title, "开源") || strings.Contains(strings.ReplaceAll(strings.ToLower(title), "-", " "), "open source") {
		kind = "open"
	}
	return kind + ":" + name + ":" + strings.ToLower(m[2]+":"+m[3])
}
func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}
