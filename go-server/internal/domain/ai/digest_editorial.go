package ai

import (
	"regexp"
	"strings"
)

// Keep the clause rules aligned with the legacy issue renderer in Grabby News.
var digestSentences = regexp.MustCompile(`[^。！？!?\r\n]+[。！？!?]*|[。！？!?]+|[\r\n]+`)
var digestClauses = regexp.MustCompile(`[^，,；;]+[，,；;]*|[，,；;]+`)
var readerClause = regexp.MustCompile(`^(?:(?:根据|基于|结合|考虑到|符合|与|和|对照|关联|匹配|针对)?(?:你|您|读者)(?:(?:的|对|近期|最近|曾|此前|过去|平时).*(?:画像|兴趣|偏好|点赞|收藏|浏览|阅读记录|关注)|点赞|收藏|感兴趣)|(?:近期用户|读者近期)(?:点赞|收藏|关注)|本(?:条|文|新闻|则).*(?:兴趣|偏好|画像).*(?:相关|关系|关联|匹配|契合))`)
var leadingDigestConjunction = regexp.MustCompile(`^(?:但是|但|而且|且)\s*`)

// StripDigestPersonalization removes selection commentary while keeping the
// adjacent factual analysis, including clauses in the same sentence.
func StripDigestPersonalization(text string) string {
	var clean strings.Builder
	for _, sentence := range digestSentences.FindAllString(text, -1) {
		body := strings.TrimRight(sentence, "。！？!?")
		var kept strings.Builder
		removed, gap := false, false
		for _, clause := range digestClauses.FindAllString(body, -1) {
			candidate := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(clause), ">-* "))
			if readerClause.MatchString(candidate) {
				removed, gap = true, true
				continue
			}
			if gap {
				clause = leadingDigestConjunction.ReplaceAllString(strings.TrimSpace(clause), "")
				gap = false
			}
			kept.WriteString(clause)
		}
		if !removed {
			clean.WriteString(sentence)
		} else if remaining := strings.TrimRight(strings.TrimSpace(kept.String()), "，,；;"); remaining != "" {
			clean.WriteString(remaining)
			clean.WriteString(sentence[len(body):])
		}
	}
	return strings.TrimSpace(clean.String())
}
