package curation

import (
	"fmt"
	"regexp"
	"strings"
)

// DraftCard represents one editable unit (a single X tweet in a thread, a
// single slide in a Xiaohongshu carousel, or one section of an article).
type DraftCard struct {
	Heading string `json:"heading,omitempty"`
	Body    string `json:"body"`
}

var (
	reThreadPrefix = regexp.MustCompile(`^(\d+)(?:/\d*)?/\s*`)
	reSlidePrefix  = regexp.MustCompile(`^(?:P\d+|p\d+|第\s*\d+\s*页|尾页|封面页|封面)\s*[:：\-—·|]?\s*(.*)$`)
	reNumberedItem = regexp.MustCompile(`^(?:[1-9]\d?[\.、\)]|[1-9]️⃣)\s*(.+)$`)
	reHeadingLine  = regexp.MustCompile(`^#{1,3}\s+(.+)$`)
)

// SplitDraftCards parses a flat Markdown draft into editable cards according to
// the target platform and format.
func SplitDraftCards(title, draft, platform, format string) []DraftCard {
	draft = strings.TrimSpace(strings.ReplaceAll(draft, "\r\n", "\n"))
	title = strings.TrimSpace(title)
	if draft == "" {
		return []DraftCard{{Heading: title, Body: ""}}
	}

	if platform == "X" && format == "article" {
		if cards := splitThreadCards(draft); len(cards) > 0 {
			return cards
		}
	}

	// Explicit horizontal rule divider (---) works across all platforms.
	if strings.Contains(draft, "\n---\n") {
		rawParts := strings.Split(draft, "\n---\n")
		var cards []DraftCard
		for _, part := range rawParts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			cards = append(cards, parseCardBlock(part))
		}
		if len(cards) > 0 {
			return cards
		}
	}

	// Markdown heading or Xiaohongshu slide/numbered-item splitting.
	lines := strings.Split(draft, "\n")
	var cards []DraftCard
	var cur *DraftCard
	flush := func() {
		if cur == nil {
			return
		}
		cur.Heading = strings.TrimSpace(cur.Heading)
		cur.Body = strings.TrimSpace(cur.Body)
		if cur.Heading != "" || cur.Body != "" {
			cards = append(cards, *cur)
		}
		cur = nil
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := reHeadingLine.FindStringSubmatch(trimmed); m != nil {
			flush()
			cur = &DraftCard{Heading: strings.TrimSpace(m[1])}
			continue
		}
		if platform == "小红书" {
			if m := reSlidePrefix.FindStringSubmatch(trimmed); m != nil {
				flush()
				heading := strings.TrimSpace(m[1])
				if heading == "" {
					heading = trimmed
				}
				cur = &DraftCard{Heading: heading}
				continue
			}
			if m := reNumberedItem.FindStringSubmatch(trimmed); m != nil {
				flush()
				cur = &DraftCard{Heading: strings.TrimSpace(m[1])}
				continue
			}
		}
		if cur == nil {
			cur = &DraftCard{}
		}
		if cur.Body == "" {
			cur.Body = line
		} else {
			cur.Body += "\n" + line
		}
	}
	flush()

	// For Xiaohongshu, ensure a dedicated cover card if we split into multiple
	// body cards and none already carries the title as P1.
	if platform == "小红书" && len(cards) >= 2 && title != "" {
		first := cards[0]
		if first.Heading == "" {
			cards[0].Heading = title
		} else if first.Heading != title && !strings.Contains(first.Heading, "封面") {
			cards = append([]DraftCard{{Heading: title, Body: ""}}, cards...)
		}
	}

	if len(cards) > 1 {
		return cards
	}

	// Fallback: keep as a single card (e.g. X single post or short note).
	return []DraftCard{{Heading: title, Body: draft}}
}

func splitThreadCards(draft string) []DraftCard {
	lines := strings.Split(draft, "\n")
	var cards []DraftCard
	var cur *DraftCard
	flush := func() {
		if cur == nil {
			return
		}
		cur.Body = strings.TrimSpace(cur.Body)
		if cur.Body != "" {
			cards = append(cards, *cur)
		}
		cur = nil
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if reThreadPrefix.MatchString(trimmed) {
			flush()
			body := reThreadPrefix.ReplaceAllString(trimmed, "")
			cur = &DraftCard{Body: body}
			continue
		}
		if cur == nil {
			if trimmed == "" {
				continue
			}
			cur = &DraftCard{Body: line}
			continue
		}
		cur.Body += "\n" + line
	}
	flush()
	if len(cards) <= 1 {
		return nil
	}
	for i := range cards {
		cards[i].Heading = fmt.Sprintf("%d/%d", i+1, len(cards))
	}
	return cards
}

func parseCardBlock(part string) DraftCard {
	lines := strings.SplitN(part, "\n", 2)
	first := strings.TrimSpace(lines[0])
	rest := ""
	if len(lines) == 2 {
		rest = strings.TrimSpace(lines[1])
	}
	if m := reHeadingLine.FindStringSubmatch(first); m != nil {
		return DraftCard{Heading: strings.TrimSpace(m[1]), Body: rest}
	}
	if m := reSlidePrefix.FindStringSubmatch(first); m != nil {
		h := strings.TrimSpace(m[1])
		if h == "" {
			h = first
		}
		return DraftCard{Heading: h, Body: rest}
	}
	return DraftCard{Body: part}
}

// JoinDraftCards serializes edited cards back into the platform's canonical
// Markdown draft string.
func JoinDraftCards(cards []DraftCard, platform, format string) string {
	var parts []string
	if platform == "X" && format == "article" {
		n := 0
		for _, c := range cards {
			body := strings.TrimSpace(reThreadPrefix.ReplaceAllString(strings.TrimSpace(c.Body), ""))
			if body == "" {
				continue
			}
			n++
			parts = append(parts, fmt.Sprintf("%d/ %s", n, body))
		}
		return strings.Join(parts, "\n\n")
	}
	for i, c := range cards {
		h := strings.TrimSpace(c.Heading)
		b := strings.TrimSpace(c.Body)
		if h == "" && b == "" {
			continue
		}
		if platform == "小红书" && len(cards) > 1 {
			label := fmt.Sprintf("P%d", i+1)
			if i == 0 && h != "" {
				if b != "" {
					parts = append(parts, fmt.Sprintf("## %s %s\n%s", label, h, b))
				} else {
					parts = append(parts, fmt.Sprintf("## %s %s", label, h))
				}
			} else if h != "" {
				parts = append(parts, fmt.Sprintf("## %s\n%s", h, b))
			} else {
				parts = append(parts, b)
			}
			continue
		}
		if h != "" && len(cards) > 1 {
			parts = append(parts, fmt.Sprintf("## %s\n\n%s", h, b))
		} else {
			parts = append(parts, b)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}

// CheckDraftQuality runs deterministic, zero-token structural checks before
// publishing (length limits, leftover internal meta-phrases, thread overflow).
func CheckDraftQuality(title, draft, platform, format string) []string {
	var issues []string
	title = strings.TrimSpace(title)
	draft = strings.TrimSpace(draft)
	titleLen := len([]rune(title))
	bodyLen := len([]rune(draft))

	switch platform {
	case "X":
		if format == "article" {
			cards := SplitDraftCards(title, draft, platform, format)
			for i, c := range cards {
				if n := len([]rune(strings.TrimSpace(c.Body))); n > 130 {
					issues = append(issues, fmt.Sprintf("X 线程第 %d 条为 %d 字，建议压到 130 字以内", i+1, n))
				}
			}
		} else if format == "post" && bodyLen > 140 {
			issues = append(issues, fmt.Sprintf("X 单帖为 %d 字，超出 140 汉字建议上限", bodyLen))
		}
	case "小红书":
		if titleLen > 20 {
			issues = append(issues, fmt.Sprintf("小红书标题为 %d 字，超过 20 字会被截断", titleLen))
		}
		if bodyLen > 900 {
			issues = append(issues, fmt.Sprintf("小红书正文为 %d 字，超过 900 字上限", bodyLen))
		}
		if !strings.Contains(draft, "#") {
			issues = append(issues, "小红书正文缺少 #标签（建议附 3-5 个）")
		}
	}

	banned := []string{"素材 1", "素材 2", "素材文章指出", "证据说明", "未独立核验", "以上来自转述"}
	for _, phrase := range banned {
		if strings.Contains(draft, phrase) || strings.Contains(title, phrase) {
			issues = append(issues, fmt.Sprintf("检测到疑似内部元话语「%s」，建议点「更像人话」清理", phrase))
			break
		}
	}
	return issues
}
