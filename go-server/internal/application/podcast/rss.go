package podcast

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	domainai "go-server/internal/domain/ai"
)

// SiteIndex is written to R2 as `index.json` and read by the Astro web site.
type SiteIndex struct {
	Version     int          `json:"version"`
	UpdatedAt   time.Time    `json:"updated_at"`
	Podcast     PodcastMeta  `json:"podcast"`
	Episodes    []IndexEntry `json:"episodes"`
}

// PodcastMeta holds channel-level metadata shared by the web site and Podcast RSS feed.
type PodcastMeta struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Author      string `json:"author"`
	SiteURL     string `json:"site_url"`
	FeedURL     string `json:"feed_url"`
	CoverURL    string `json:"cover_url"`
	Language    string `json:"language"`
}

// IndexEntry is one daily digest + podcast episode in `index.json`.
type IndexEntry struct {
	Slug            string    `json:"slug"` // e.g. "2026-12-05-daily"
	Date            string    `json:"date"` // YYYY-MM-DD
	ReportType      string    `json:"report_type"`
	Title           string    `json:"title"`
	Summary         string    `json:"summary"`
	TotalItems      int       `json:"total_items"`
	QualityItems    int       `json:"quality_items"`
	ModelUsed       string    `json:"model_used,omitempty"`
	GeneratedAt     time.Time `json:"generated_at"`
	ReportJSONURL   string    `json:"report_json_url"`
	ReportMDURL     string    `json:"report_md_url"`
	AudioURL        string    `json:"audio_url,omitempty"`
	AudioBytes      int64     `json:"audio_bytes,omitempty"`
	DurationSeconds int       `json:"duration_seconds,omitempty"`
	TTSProvider     string    `json:"tts_provider,omitempty"`
	TTSVoice        string    `json:"tts_voice,omitempty"`
}

// PublishedReportDocument is stored on R2 as `reports/{slug}.json` so the Astro
// site can render both the full structured digest AND the podcast audio/transcript.
type PublishedReportDocument struct {
	Slug            string        `json:"slug"`
	Date            string        `json:"date"`
	ReportType      string        `json:"report_type"`
	Title           string        `json:"title"`
	Summary         string        `json:"summary"`
	TotalItems      int           `json:"total_items"`
	QualityItems    int           `json:"quality_items"`
	ModelUsed       string        `json:"model_used,omitempty"`
	GeneratedAt     time.Time     `json:"generated_at"`
	Format          string        `json:"format"` // "json" | "markdown"
	Structured      *ParsedReport `json:"structured,omitempty"`
	Markdown        string        `json:"markdown"`
	PodcastScript   string        `json:"podcast_script,omitempty"`
	AudioURL        string        `json:"audio_url,omitempty"`
	AudioBytes      int64         `json:"audio_bytes,omitempty"`
	DurationSeconds int           `json:"duration_seconds,omitempty"`
	TTSProvider     string        `json:"tts_provider,omitempty"`
	TTSVoice        string        `json:"tts_voice,omitempty"`
}

// EpisodeSlug returns the canonical slug for a report date and type (e.g., "2026-12-05-daily").
func EpisodeSlug(date, reportType string) string {
	rt := strings.TrimSpace(reportType)
	if rt == "" {
		rt = "daily"
	}
	return fmt.Sprintf("%s-%s", strings.TrimSpace(date), rt)
}

// FormatITunesDuration formats seconds as HH:MM:SS or MM:SS for <itunes:duration>.
func FormatITunesDuration(seconds int) string {
	if seconds <= 0 {
		return "00:00"
	}
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

// BuildPodcastRSS builds a valid RSS 2.0 + Apple Podcasts (iTunes) + Podcast Namespace XML feed.
func BuildPodcastRSS(meta PodcastMeta, reports []domainai.AIDailyReport, resolveAudioURL func(domainai.AIDailyReport) string) string {
	siteURL := strings.TrimRight(meta.SiteURL, "/")
	if siteURL == "" {
		siteURL = "https://grabby.eztoolab.com"
	}
	feedURL := meta.FeedURL
	if feedURL == "" {
		feedURL = siteURL + "/podcast.xml"
	}
	coverURL := meta.CoverURL
	if coverURL == "" {
		coverURL = siteURL + "/podcast-cover.png"
	}
	lang := meta.Language
	if lang == "" {
		lang = "zh-cn"
	}

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buf.WriteString(`<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:podcast="https://podcastindex.org/namespace/1.0">` + "\n")
	buf.WriteString("<channel>\n")
	buf.WriteString("  <title>" + escapeXML(meta.Title) + "</title>\n")
	buf.WriteString("  <link>" + escapeXML(siteURL) + "</link>\n")
	buf.WriteString("  <description>" + escapeXML(meta.Description) + "</description>\n")
	buf.WriteString("  <language>" + escapeXML(lang) + "</language>\n")
	buf.WriteString(fmt.Sprintf("  <atom:link href=\"%s\" rel=\"self\" type=\"application/rss+xml\" />\n", escapeXML(feedURL)))
	buf.WriteString("  <lastBuildDate>" + time.Now().UTC().Format(time.RFC1123Z) + "</lastBuildDate>\n")
	buf.WriteString("  <generator>Grabby Daily Podcast Publisher</generator>\n")
	buf.WriteString("  <itunes:author>" + escapeXML(meta.Author) + "</itunes:author>\n")
	buf.WriteString("  <itunes:summary>" + escapeXML(meta.Description) + "</itunes:summary>\n")
	buf.WriteString("  <itunes:type>episodic</itunes:type>\n")
	buf.WriteString("  <itunes:explicit>false</itunes:explicit>\n")
	buf.WriteString("  <itunes:owner>\n")
	buf.WriteString("    <itunes:name>" + escapeXML(meta.Author) + "</itunes:name>\n")
	buf.WriteString("  </itunes:owner>\n")
	buf.WriteString(fmt.Sprintf("  <itunes:image href=\"%s\" />\n", escapeXML(coverURL)))
	buf.WriteString("  <image>\n")
	buf.WriteString("    <url>" + escapeXML(coverURL) + "</url>\n")
	buf.WriteString("    <title>" + escapeXML(meta.Title) + "</title>\n")
	buf.WriteString("    <link>" + escapeXML(siteURL) + "</link>\n")
	buf.WriteString("  </image>\n")
	buf.WriteString("  <itunes:category text=\"Technology\">\n")
	buf.WriteString("    <itunes:category text=\"Tech News\" />\n")
	buf.WriteString("  </itunes:category>\n")

	for _, r := range reports {
		audioURL := ""
		if resolveAudioURL != nil {
			audioURL = resolveAudioURL(r)
		} else {
			audioURL = r.AudioURL
		}
		if strings.TrimSpace(audioURL) == "" {
			continue
		}
		slug := EpisodeSlug(r.ReportDate, r.ReportType)
		pageURL := fmt.Sprintf("%s/issue/%s", siteURL, slug)
		summary := BuildEpisodeSummary(r)
		showNotes := RenderShowNotesHTML(r, pageURL)
		pubDate := r.GeneratedAt
		if pubDate.IsZero() {
			pubDate = time.Now().UTC()
		}
		length := r.AudioBytes
		if length <= 0 {
			length = 1
		}

		buf.WriteString("  <item>\n")
		buf.WriteString("    <title>" + escapeXML(r.Title) + "</title>\n")
		buf.WriteString("    <link>" + escapeXML(pageURL) + "</link>\n")
		buf.WriteString(fmt.Sprintf("    <guid isPermaLink=\"false\">grabby-daily-%s</guid>\n", escapeXML(slug)))
		buf.WriteString("    <pubDate>" + pubDate.UTC().Format(time.RFC1123Z) + "</pubDate>\n")
		buf.WriteString("    <description>" + escapeXML(summary) + "</description>\n")
		buf.WriteString("    <itunes:title>" + escapeXML(r.Title) + "</itunes:title>\n")
		buf.WriteString("    <itunes:author>" + escapeXML(meta.Author) + "</itunes:author>\n")
		buf.WriteString("    <itunes:summary>" + escapeXML(summary) + "</itunes:summary>\n")
		buf.WriteString("    <itunes:explicit>false</itunes:explicit>\n")
		buf.WriteString("    <itunes:episodeType>full</itunes:episodeType>\n")
		if r.AudioDuration > 0 {
			buf.WriteString("    <itunes:duration>" + FormatITunesDuration(r.AudioDuration) + "</itunes:duration>\n")
		}
		buf.WriteString(fmt.Sprintf("    <enclosure url=\"%s\" length=\"%d\" type=\"audio/mpeg\" />\n", escapeXML(audioURL), length))
		buf.WriteString("    <content:encoded><![CDATA[" + strings.ReplaceAll(showNotes, "]]>", "]]]]><![CDATA[>") + "]]></content:encoded>\n")
		buf.WriteString("  </item>\n")
	}

	buf.WriteString("</channel>\n")
	buf.WriteString("</rss>\n")
	return buf.String()
}

func escapeXML(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
