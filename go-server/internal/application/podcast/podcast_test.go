package podcast

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domainai "go-server/internal/domain/ai"
)

const sampleJSONReport = `{
  "title": "Grabby AI 智能日报 · 2026-12-05",
  "date": "2026-12-05",
  "editor": "Grabby AI 日报主编",
  "sections": {
    "headline": {
      "title": "📰 今日头条",
      "items": [
        {
          "title": "小米开源 MiMo-V2.5-TTS 语音大模型",
          "summary": "支持自然语言控制音色与情绪，开放免费 API 调用。",
          "source": "TechNews",
          "link": "https://example.com/mimo",
          "score": "9/10",
          "comment": "个人开发者可零成本构建高质量播客工作流。"
        }
      ]
    },
    "dashboard": {
      "title": "📊 数据看板",
      "items": [
        {"title": "今日共抓取资讯", "value": "120 条"}
      ]
    }
  }
}`

func TestBuildScriptAndMarkdown(t *testing.T) {
	report := domainai.AIDailyReport{
		ReportDate:   "2026-12-05",
		ReportType:   "daily",
		Title:        "Grabby AI 智能日报 · 2026-12-05",
		Content:      sampleJSONReport,
		TotalItems:   120,
		QualityItems: 15,
	}

	script := BuildScript(report)
	if !strings.Contains(script, "2026年12月5日") || !strings.Contains(script, "小米开源 MiMo-V2.5-TTS") {
		t.Fatalf("script missing expected content: %s", script)
	}
	if strings.Contains(script, "抓取") || strings.Contains(script, "精选出") {
		t.Errorf("script should not contain capture/selection count filler: %s", script)
	}
	if strings.Contains(script, "📰") || strings.Contains(script, "数据看板") {
		t.Errorf("script should strip emoji and skip dashboard: %s", script)
	}

	custom := BuildScriptWithTemplate(report, "现在是{{.Date}} {{.Weekday}} {{.Time}}，开始播报：\n{{.NewsBody}}")
	if !strings.Contains(custom, "现在是2026年12月5日 星期六") || !strings.Contains(custom, "小米开源 MiMo-V2.5-TTS") {
		t.Errorf("custom template failed: %s", custom)
	}

	md := RenderMarkdown(report)
	if !strings.Contains(md, "### [小米开源 MiMo-V2.5-TTS 语音大模型](https://example.com/mimo)") {
		t.Errorf("markdown missing linked item: %s", md)
	}
}

func TestBuildPodcastRSS(t *testing.T) {
	meta := PodcastMeta{
		Title:       "Grabby AI 每日播客",
		Description: "每日精选 AI 日报播客",
		Author:      "Grabby AI",
		SiteURL:     "https://daily.example.com",
		FeedURL:     "https://daily.example.com/podcast.xml",
		CoverURL:    "https://daily.example.com/podcast-cover.png",
	}
	reports := []domainai.AIDailyReport{
		{
			ReportDate:    "2026-12-05",
			ReportType:    "daily",
			Title:         "Grabby AI 智能日报 · 2026-12-05",
			Content:       sampleJSONReport,
			AudioURL:      "https://r2.example.com/audio/2026-12-05-daily.mp3",
			AudioBytes:    1048576,
			AudioDuration: 245,
			GeneratedAt:   time.Date(2026, 12, 5, 8, 30, 0, 0, time.UTC),
		},
	}

	rssXML := BuildPodcastRSS(meta, reports, nil)
	// Verify valid XML
	var doc any
	if err := xml.Unmarshal([]byte(rssXML), &doc); err != nil {
		t.Fatalf("generated Podcast RSS is invalid XML: %v\n%s", err, rssXML)
	}
	for _, want := range []string{
		`xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"`,
		`<enclosure url="https://r2.example.com/audio/2026-12-05-daily.mp3" length="1048576" type="audio/mpeg" />`,
		`<itunes:duration>04:05</itunes:duration>`,
		`<itunes:author>Grabby AI</itunes:author>`,
		`<guid isPermaLink="false">grabby-daily-2026-12-05-daily</guid>`,
	} {
		if !strings.Contains(rssXML, want) {
			t.Errorf("RSS missing %q", want)
		}
	}
}

func TestR2ClientPutObjectSignsV4(t *testing.T) {
	var gotAuth, gotDate, gotSHA, gotPath, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotDate = r.Header.Get("x-amz-date")
		gotSHA = r.Header.Get("x-amz-content-sha256")
		gotCT = r.Header.Get("Content-Type")
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewR2Client(R2Config{
		EndpointURL:     srv.URL,
		AccessKeyID:     "AKIA_TEST",
		SecretAccessKey: "SECRET_TEST",
		BucketName:      "grabby-daily",
		PublicBaseURL:   "https://assets.example.com",
	})
	client.httpClient = srv.Client()

	err := client.PutObject(context.Background(), "index.json", []byte(`{"ok":true}`), "application/json", "public, max-age=60")
	if err != nil {
		t.Fatalf("PutObject failed: %v", err)
	}
	if gotPath != "/grabby-daily/index.json" {
		t.Errorf("unexpected path: %s", gotPath)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 Credential=AKIA_TEST/") {
		t.Errorf("unexpected Authorization header: %s", gotAuth)
	}
	if gotDate == "" || len(gotSHA) != 64 || gotCT != "application/json" {
		t.Errorf("missing expected headers: date=%q sha=%q ct=%q", gotDate, gotSHA, gotCT)
	}
}
