package podcast

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"time"

	domainai "go-server/internal/domain/ai"
)

// ParsedReport mirrors Grabby's structured daily digest JSON document.
type ParsedReport struct {
	Title    string                   `json:"title"`
	Date     string                   `json:"date"`
	Editor   string                   `json:"editor"`
	Sections map[string]ReportSection `json:"sections"`
}

// ReportSection is one named section in a structured daily digest.
type ReportSection struct {
	Title string       `json:"title"`
	Items []ReportItem `json:"items"`
}

// ReportItem is one news item or dashboard metric inside a section.
type ReportItem struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Source  string `json:"source,omitempty"`
	Link    string `json:"link,omitempty"`
	Score   string `json:"score,omitempty"`
	Comment string `json:"comment,omitempty"`
	Value   string `json:"value,omitempty"`
}

var (
	mdLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	mdHeadingRe = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	mdSyntaxRe  = regexp.MustCompile("[*_`~>#]+")
	emojiRe     = regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]`)
)

// ParseReportContent parses a structured JSON report, returning nil if content is legacy Markdown.
func ParseReportContent(content string) *ParsedReport {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var parsed ParsedReport
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return nil
	}
	if len(parsed.Sections) == 0 {
		return nil
	}
	for _, section := range parsed.Sections {
		for i := range section.Items {
			item := &section.Items[i]
			item.Summary = domainai.StripDigestPersonalization(item.Summary)
			item.Comment = domainai.StripDigestPersonalization(item.Comment)
		}
	}
	return &parsed
}

// orderedSectionKeys keeps headline first, other topical sections next, and dashboard last.
func orderedSectionKeys(sections map[string]ReportSection) []string {
	keys := make([]string, 0, len(sections))
	for k := range sections {
		keys = append(keys, k)
	}
	rank := func(k string) int {
		switch strings.ToLower(k) {
		case "headline":
			return 0
		case "tech_ai", "tech", "ai":
			return 1
		case "finance", "business":
			return 2
		case "world_society", "world":
			return 3
		case "dashboard":
			return 99
		default:
			return 50
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		ri, rj := rank(keys[i]), rank(keys[j])
		if ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	return keys
}

// DefaultPodcastScriptTemplate is the concise evening-news style broadcast format:
// states today's date and time directly, then reads the news with zero meta-filler.
const DefaultPodcastScriptTemplate = `{{.Date}} {{.Time}}，欢迎收听 Grabby News {{.TypeLabel}}。

{{.NewsBody}}

以上就是本期全部内容，感谢收听。`

// BuildScript converts a daily report into a clean, news-broadcast Chinese script using the default template.
func BuildScript(report domainai.AIDailyReport) string {
	return BuildScriptWithTemplate(report, "")
}

// BuildScriptWithTemplate converts a daily report into a spoken broadcast script using
// an optional custom template from Settings. Supported placeholders:
// {{.Date}}, {{.Time}}, {{.Weekday}}, {{.TypeLabel}}, {{.Title}}, {{.NewsBody}}.
func BuildScriptWithTemplate(report domainai.AIDailyReport, customTemplate string) string {
	typeLabel := "日报"
	switch report.ReportType {
	case "morning":
		typeLabel = "早报"
	case "evening":
		typeLabel = "晚报"
	}

	newsBody := buildNewsBody(report)
	dateLabel, timeLabel, weekdayLabel := formatSpokenDateTime(report)

	tmpl := strings.TrimSpace(customTemplate)
	if tmpl == "" {
		tmpl = DefaultPodcastScriptTemplate
	}

	hasNewsPlaceholder := strings.Contains(tmpl, "{{.NewsBody}}")
	replacer := strings.NewReplacer(
		"{{.Date}}", dateLabel,
		"{{.Time}}", timeLabel,
		"{{.Weekday}}", weekdayLabel,
		"{{.TypeLabel}}", typeLabel,
		"{{.Title}}", cleanSpokenText(report.Title),
		"{{.NewsBody}}", newsBody,
	)
	out := strings.TrimSpace(replacer.Replace(tmpl))
	if !hasNewsPlaceholder && newsBody != "" {
		out = out + "\n\n" + newsBody
	}
	return strings.TrimSpace(out)
}

func buildNewsBody(report domainai.AIDailyReport) string {
	parsed := ParseReportContent(report.Content)
	if parsed == nil {
		return cleanMarkdownForSpeech(domainai.StripDigestPersonalization(report.Content))
	}

	var b strings.Builder
	keys := orderedSectionKeys(parsed.Sections)
	for _, key := range keys {
		if strings.EqualFold(key, "dashboard") {
			continue
		}
		sec := parsed.Sections[key]
		if len(sec.Items) == 0 {
			continue
		}
		secTitle := cleanSpokenText(sec.Title)
		if secTitle != "" {
			fmt.Fprintf(&b, "%s。\n", secTitle)
		}
		for _, item := range sec.Items {
			title := cleanSpokenText(item.Title)
			summary := cleanSpokenText(item.Summary)
			comment := cleanSpokenText(item.Comment)
			if title == "" && summary == "" {
				continue
			}
			if title != "" {
				b.WriteString(title)
				if !endsWithSentencePunctuation(title) {
					b.WriteString("。")
				}
			}
			if summary != "" {
				b.WriteString(summary)
				if !endsWithSentencePunctuation(summary) {
					b.WriteString("。")
				}
			}
			if comment != "" {
				b.WriteString(comment)
				if !endsWithSentencePunctuation(comment) {
					b.WriteString("。")
				}
			}
			b.WriteString("\n\n")
		}
	}
	return strings.TrimSpace(b.String())
}

var chineseWeekdays = [7]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}

func formatSpokenDateTime(report domainai.AIDailyReport) (dateStr, timeStr, weekdayStr string) {
	now := report.GeneratedAt
	if now.IsZero() {
		now = time.Now()
	}
	now = now.Local()

	if parsedDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(report.ReportDate), time.Local); err == nil {
		dateStr = fmt.Sprintf("%d年%d月%d日", parsedDate.Year(), int(parsedDate.Month()), parsedDate.Day())
		weekdayStr = chineseWeekdays[parsedDate.Weekday()]
	} else {
		dateStr = fmt.Sprintf("%d年%d月%d日", now.Year(), int(now.Month()), now.Day())
		weekdayStr = chineseWeekdays[now.Weekday()]
	}

	hour := now.Hour()
	min := now.Minute()
	period := "晚上"
	switch {
	case hour < 6:
		period = "凌晨"
	case hour < 12:
		period = "上午"
	case hour < 14:
		period = "中午"
	case hour < 18:
		period = "下午"
	}
	if min == 0 {
		timeStr = fmt.Sprintf("%s%d点", period, hour)
	} else {
		timeStr = fmt.Sprintf("%s%d点%02d分", period, hour, min)
	}
	return dateStr, timeStr, weekdayStr
}

// BuildEpisodeSummary returns a concise 1-2 sentence summary for index.json and RSS <itunes:summary>.
func BuildEpisodeSummary(report domainai.AIDailyReport) string {
	parsed := ParseReportContent(report.Content)
	if parsed == nil {
		plain := cleanMarkdownForSpeech(domainai.StripDigestPersonalization(report.Content))
		runes := []rune(plain)
		if len(runes) > 160 {
			return string(runes[:160]) + "…"
		}
		return plain
	}
	var headlines []string
	for _, key := range orderedSectionKeys(parsed.Sections) {
		if strings.EqualFold(key, "dashboard") {
			continue
		}
		for _, item := range parsed.Sections[key].Items {
			if t := cleanSpokenText(item.Title); t != "" {
				headlines = append(headlines, t)
				if len(headlines) >= 3 {
					break
				}
			}
		}
		if len(headlines) >= 3 {
			break
		}
	}
	if len(headlines) == 0 {
		return fmt.Sprintf("%s Grabby AI 每日精选日报与音频播客。", report.ReportDate)
	}
	return "本期看点：" + strings.Join(headlines, "；") + "。"
}

// RenderMarkdown converts a daily report into a clean, readable Markdown archive document.
func RenderMarkdown(report domainai.AIDailyReport) string {
	parsed := ParseReportContent(report.Content)
	if parsed == nil {
		return domainai.StripDigestPersonalization(report.Content)
	}
	var b strings.Builder
	title := parsed.Title
	if title == "" {
		title = report.Title
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- 日期：%s\n- 抓取总数：%d\n- 精选候选：%d\n\n", report.ReportDate, report.TotalItems, report.QualityItems)

	for _, key := range orderedSectionKeys(parsed.Sections) {
		sec := parsed.Sections[key]
		if len(sec.Items) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## %s\n\n", sec.Title)
		if strings.EqualFold(key, "dashboard") {
			for _, item := range sec.Items {
				val := item.Value
				if val == "" {
					val = item.Summary
				}
				fmt.Fprintf(&b, "- **%s**：%s\n", item.Title, val)
			}
			b.WriteString("\n")
			continue
		}
		for _, item := range sec.Items {
			if item.Link != "" {
				fmt.Fprintf(&b, "### [%s](%s)\n\n", item.Title, item.Link)
			} else {
				fmt.Fprintf(&b, "### %s\n\n", item.Title)
			}
			if item.Summary != "" {
				fmt.Fprintf(&b, "%s\n\n", item.Summary)
			}
			if item.Comment != "" {
				fmt.Fprintf(&b, "> **编辑点评**：%s\n\n", item.Comment)
			}
			meta := make([]string, 0, 2)
			if item.Source != "" {
				meta = append(meta, "来源："+item.Source)
			}
			if item.Score != "" {
				meta = append(meta, "评分："+item.Score)
			}
			if len(meta) > 0 {
				fmt.Fprintf(&b, "*%s*\n\n", strings.Join(meta, " · "))
			}
		}
	}
	return strings.TrimSpace(b.String()) + "\n"
}

// RenderShowNotesHTML creates clean HTML show notes for Podcast RSS <content:encoded>.
func RenderShowNotesHTML(report domainai.AIDailyReport, pageURL string) string {
	parsed := ParseReportContent(report.Content)
	var b strings.Builder
	if pageURL != "" {
		fmt.Fprintf(&b, `<p><a href="%s">在网页端阅读完整日报与原文链接</a></p>`, html.EscapeString(pageURL))
	}
	if parsed == nil {
		fmt.Fprintf(&b, "<p>%s</p>", html.EscapeString(BuildEpisodeSummary(report)))
		return b.String()
	}
	for _, key := range orderedSectionKeys(parsed.Sections) {
		if strings.EqualFold(key, "dashboard") {
			continue
		}
		sec := parsed.Sections[key]
		if len(sec.Items) == 0 {
			continue
		}
		fmt.Fprintf(&b, "<h3>%s</h3><ul>", html.EscapeString(sec.Title))
		for _, item := range sec.Items {
			b.WriteString("<li>")
			if item.Link != "" {
				fmt.Fprintf(&b, `<a href="%s"><strong>%s</strong></a>`, html.EscapeString(item.Link), html.EscapeString(item.Title))
			} else {
				fmt.Fprintf(&b, "<strong>%s</strong>", html.EscapeString(item.Title))
			}
			if item.Summary != "" {
				fmt.Fprintf(&b, " — %s", html.EscapeString(item.Summary))
			}
			if item.Comment != "" {
				fmt.Fprintf(&b, "（%s）", html.EscapeString(item.Comment))
			}
			b.WriteString("</li>")
		}
		b.WriteString("</ul>")
	}
	return b.String()
}

func cleanSpokenText(s string) string {
	s = emojiRe.ReplaceAllString(s, "")
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.TrimSpace(s)
	return s
}

func cleanMarkdownForSpeech(md string) string {
	s := mdLinkRe.ReplaceAllString(md, "$1")
	s = mdHeadingRe.ReplaceAllString(s, "")
	s = mdSyntaxRe.ReplaceAllString(s, "")
	s = emojiRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func endsWithSentencePunctuation(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	r := []rune(s)
	switch r[len(r)-1] {
	case '。', '！', '？', '.', '!', '?', '；', ';':
		return true
	default:
		return false
	}
}
