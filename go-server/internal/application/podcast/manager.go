package podcast

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"go-server/internal/application/tts"
	domainai "go-server/internal/domain/ai"
	"go-server/internal/infrastructure/sqlite"
)

// SettingsProvider returns the live AI/TTS/R2 settings.
type SettingsProvider interface {
	Settings() domainai.AISettings
}

// Manager orchestrates podcast audio generation and Cloudflare R2 publishing.
type Manager struct {
	db               *sqlite.Database
	settingsProvider SettingsProvider
	synthesizer      *tts.Synthesizer
	audioDir         string
	logger           *zap.Logger
}

// NewManager creates a podcast Manager. audioDir defaults to "./podcasts" if empty.
func NewManager(db *sqlite.Database, settingsProvider SettingsProvider, audioDir string, logger *zap.Logger) *Manager {
	if strings.TrimSpace(audioDir) == "" {
		audioDir = filepath.Join(".", "podcasts")
	}
	return &Manager{
		db:               db,
		settingsProvider: settingsProvider,
		synthesizer:      tts.NewSynthesizer(),
		audioDir:         audioDir,
		logger:           logger,
	}
}

// AudioDir returns the local directory where generated podcast MP3s are stored.
func (m *Manager) AudioDir() string {
	return m.audioDir
}

// GenerateForReport converts a daily report into a spoken MP3 podcast, saves it locally,
// updates SQLite, and publishes to Cloudflare R2 if R2Enabled is true.
func (m *Manager) GenerateForReport(ctx context.Context, report *domainai.AIDailyReport) (*domainai.AIDailyReport, error) {
	if report == nil {
		return nil, fmt.Errorf("report is nil")
	}
	started := time.Now()
	slug := EpisodeSlug(report.ReportDate, report.ReportType)
	ttsLogID, _ := m.db.StartTaskLog("tts_podcast", slug, "auto")

	settings := domainai.NormalizeAISettings(m.settingsProvider.Settings())
	script := BuildScriptWithTemplate(*report, settings.PodcastScriptPrompt)

	m.logger.Info("Generating podcast audio for daily report",
		zap.String("date", report.ReportDate),
		zap.String("type", report.ReportType),
		zap.String("provider", settings.TTSProvider))

	res, err := m.synthesizer.Synthesize(ctx, settings, script)
	if err != nil {
		_ = m.db.FinishTaskLog(ttsLogID, "failed", "", err.Error(), time.Since(started).Milliseconds())
		return nil, fmt.Errorf("synthesize podcast audio: %w", err)
	}

	if err := os.MkdirAll(m.audioDir, 0755); err != nil {
		_ = m.db.FinishTaskLog(ttsLogID, "failed", "", err.Error(), time.Since(started).Milliseconds())
		return nil, fmt.Errorf("create podcast audio dir: %w", err)
	}
	audioPath := filepath.Join(m.audioDir, slug+".mp3")
	if err := os.WriteFile(audioPath, res.Audio, 0644); err != nil {
		_ = m.db.FinishTaskLog(ttsLogID, "failed", "", err.Error(), time.Since(started).Milliseconds())
		return nil, fmt.Errorf("write podcast audio file: %w", err)
	}

	report.PodcastScript = script
	report.AudioPath = audioPath
	report.AudioBytes = int64(len(res.Audio))
	report.AudioDuration = res.DurationSeconds
	report.TTSProvider = res.Provider
	report.TTSVoice = res.Voice

	if err := m.db.UpdateAIDailyReportPodcast(*report); err != nil {
		_ = m.db.FinishTaskLog(ttsLogID, "failed", "", err.Error(), time.Since(started).Milliseconds())
		return nil, fmt.Errorf("save podcast metadata to db: %w", err)
	}

	_ = m.db.FinishTaskLog(
		ttsLogID,
		"success",
		fmt.Sprintf("%s (%s) · 时长 %s · %.1f KB", res.Provider, res.Voice, FormatITunesDuration(res.DurationSeconds), float64(len(res.Audio))/1024.0),
		"",
		time.Since(started).Milliseconds(),
	)

	m.logger.Info("Podcast audio generated",
		zap.String("slug", slug),
		zap.String("provider", res.Provider),
		zap.String("voice", res.Voice),
		zap.Int("duration_sec", res.DurationSeconds),
		zap.Int("bytes", len(res.Audio)))

	if settings.R2Enabled {
		if _, err := m.PublishToR2(ctx, report); err != nil {
			m.logger.Warn("Podcast generated locally, but R2 publish failed",
				zap.String("slug", slug),
				zap.Error(err))
			return report, err
		}
	}

	return report, nil
}

// PublishToR2 uploads the daily report (JSON + Markdown), podcast MP3 (if present),
// updated site index (`index.json`), and Podcast RSS feed (`podcast.xml`) to Cloudflare R2.
func (m *Manager) PublishToR2(ctx context.Context, report *domainai.AIDailyReport) (resIndex *SiteIndex, retErr error) {
	if report == nil {
		return nil, fmt.Errorf("report is nil")
	}
	started := time.Now()
	slug := EpisodeSlug(report.ReportDate, report.ReportType)
	r2LogID, _ := m.db.StartTaskLog("r2_publish", slug, "auto")
	settings := domainai.NormalizeAISettings(m.settingsProvider.Settings())
	defer func() {
		dur := time.Since(started).Milliseconds()
		if retErr != nil {
			_ = m.db.FinishTaskLog(r2LogID, "failed", "", retErr.Error(), dur)
		} else if resIndex != nil {
			files := "JSON/MD/RSS"
			if report.AudioPath != "" {
				files = "JSON/MD/MP3/RSS"
			}
			summary := fmt.Sprintf("Bucket %s · 已索引 %d 期 · %s 已更新", settings.R2BucketName, len(resIndex.Episodes), files)
			_ = m.db.FinishTaskLog(r2LogID, "success", summary, "", dur)
		}
	}()

	r2Cfg := R2Config{
		AccountID:       settings.R2AccountID,
		AccessKeyID:     settings.R2AccessKeyID,
		SecretAccessKey: settings.R2SecretAccessKey,
		BucketName:      settings.R2BucketName,
		PublicBaseURL:   settings.R2PublicBaseURL,
		Prefix:          settings.R2Prefix,
	}
	if err := r2Cfg.Validate(); err != nil {
		return nil, err
	}

	client := NewR2Client(r2Cfg)

	// 1. Upload audio MP3 if available on disk
	audioRel := fmt.Sprintf("audio/%s.mp3", slug)
	if report.AudioPath != "" {
		audioBytes, err := os.ReadFile(report.AudioPath)
		if err != nil {
			return nil, fmt.Errorf("read local podcast audio %s: %w", report.AudioPath, err)
		}
		if err := client.PutObject(ctx, r2Cfg.ObjectKey(audioRel), audioBytes, "audio/mpeg", "public, max-age=31536000, immutable"); err != nil {
			return nil, fmt.Errorf("upload podcast audio to R2: %w", err)
		}
		report.AudioURL = r2Cfg.PublicURL(audioRel)
		report.AudioBytes = int64(len(audioBytes))
	}

	// 2. Upload structured report JSON and Markdown archive
	mdText := RenderMarkdown(*report)
	parsed := ParseReportContent(report.Content)
	format := "markdown"
	if parsed != nil {
		format = "json"
	}
	doc := PublishedReportDocument{
		Slug:            slug,
		Date:            report.ReportDate,
		ReportType:      report.ReportType,
		Title:           report.Title,
		Summary:         BuildEpisodeSummary(*report),
		TotalItems:      report.TotalItems,
		QualityItems:    report.QualityItems,
		ModelUsed:       report.ModelUsed,
		GeneratedAt:     report.GeneratedAt,
		Format:          format,
		Structured:      parsed,
		Markdown:        mdText,
		PodcastScript:   domainai.StripDigestPersonalization(report.PodcastScript),
		AudioURL:        report.AudioURL,
		AudioBytes:      report.AudioBytes,
		DurationSeconds: report.AudioDuration,
		TTSProvider:     report.TTSProvider,
		TTSVoice:        report.TTSVoice,
	}
	docBytes, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal report document: %w", err)
	}

	jsonRel := fmt.Sprintf("reports/%s.json", slug)
	mdRel := fmt.Sprintf("reports/%s.md", slug)
	if err := client.PutObject(ctx, r2Cfg.ObjectKey(jsonRel), docBytes, "application/json; charset=utf-8", "public, max-age=300"); err != nil {
		return nil, fmt.Errorf("upload report JSON to R2: %w", err)
	}
	if err := client.PutObject(ctx, r2Cfg.ObjectKey(mdRel), []byte(mdText), "text/markdown; charset=utf-8", "public, max-age=300"); err != nil {
		return nil, fmt.Errorf("upload report Markdown to R2: %w", err)
	}

	now := time.Now().UTC()
	report.R2ReportURL = r2Cfg.PublicURL(jsonRel)
	report.PublishedAt = &now
	if err := m.db.UpdateAIDailyReportPodcast(*report); err != nil {
		return nil, fmt.Errorf("update published report in db: %w", err)
	}

	// 3. Rebuild and upload master site index (`index.json`) and Podcast RSS (`podcast.xml`)
	allReports, err := m.db.GetAIDailyReports(120, "")
	if err != nil {
		return nil, fmt.Errorf("load reports for index: %w", err)
	}

	meta := buildPodcastMeta(settings, r2Cfg)
	entries := make([]IndexEntry, 0, len(allReports))
	for _, r := range allReports {
		if r.R2ReportURL == "" && r.AudioURL == "" && EpisodeSlug(r.ReportDate, r.ReportType) != slug {
			continue
		}
		eslug := EpisodeSlug(r.ReportDate, r.ReportType)
		entries = append(entries, IndexEntry{
			Slug:            eslug,
			Date:            r.ReportDate,
			ReportType:      r.ReportType,
			Title:           r.Title,
			Summary:         BuildEpisodeSummary(r),
			TotalItems:      r.TotalItems,
			QualityItems:    r.QualityItems,
			ModelUsed:       r.ModelUsed,
			GeneratedAt:     r.GeneratedAt,
			ReportJSONURL:   r2Cfg.PublicURL(fmt.Sprintf("reports/%s.json", eslug)),
			ReportMDURL:     r2Cfg.PublicURL(fmt.Sprintf("reports/%s.md", eslug)),
			AudioURL:        r.AudioURL,
			AudioBytes:      r.AudioBytes,
			DurationSeconds: r.AudioDuration,
			TTSProvider:     r.TTSProvider,
			TTSVoice:        r.TTSVoice,
		})
	}

	index := &SiteIndex{
		Version:   1,
		UpdatedAt: now,
		Podcast:   meta,
		Episodes:  entries,
	}
	indexBytes, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal site index: %w", err)
	}
	if err := client.PutObject(ctx, r2Cfg.ObjectKey("index.json"), indexBytes, "application/json; charset=utf-8", "public, max-age=60"); err != nil {
		return nil, fmt.Errorf("upload index.json to R2: %w", err)
	}

	rssXML := BuildPodcastRSS(meta, allReports, func(r domainai.AIDailyReport) string {
		return r.AudioURL
	})
	if err := client.PutObject(ctx, r2Cfg.ObjectKey("podcast.xml"), []byte(rssXML), "application/rss+xml; charset=utf-8", "public, max-age=300"); err != nil {
		return nil, fmt.Errorf("upload podcast.xml to R2: %w", err)
	}

	m.logger.Info("Published daily digest and podcast to Cloudflare R2",
		zap.String("slug", slug),
		zap.Int("total_indexed", len(entries)),
		zap.String("feed_url", meta.FeedURL))
	return index, nil
}

// TestTTS runs a short synthesis smoke test with the provided settings.
func (m *Manager) TestTTS(ctx context.Context, settings domainai.AISettings) (*tts.Result, error) {
	return m.synthesizer.Synthesize(ctx, settings, "你好，这是 Grabby 每日播客的语音合成测试。")
}

// TestR2 verifies R2 credentials and bucket connectivity.
func (m *Manager) TestR2(ctx context.Context, settings domainai.AISettings) error {
	client := NewR2Client(R2Config{
		AccountID:       settings.R2AccountID,
		AccessKeyID:     settings.R2AccessKeyID,
		SecretAccessKey: settings.R2SecretAccessKey,
		BucketName:      settings.R2BucketName,
		PublicBaseURL:   settings.R2PublicBaseURL,
		Prefix:          settings.R2Prefix,
	})
	return client.HeadBucket(ctx)
}

func buildPodcastMeta(settings domainai.AISettings, r2Cfg R2Config) PodcastMeta {
	siteURL := settings.PodcastSiteURL
	if siteURL == "" {
		siteURL = r2Cfg.PublicBaseURL
	}
	feedURL := r2Cfg.PublicURL("podcast.xml")
	if settings.PodcastSiteURL != "" {
		feedURL = strings.TrimRight(settings.PodcastSiteURL, "/") + "/podcast.xml"
	}
	coverURL := settings.PodcastCoverURL
	if coverURL == "" && siteURL != "" {
		coverURL = strings.TrimRight(siteURL, "/") + "/podcast-cover.png"
	}
	return PodcastMeta{
		Title:       settings.PodcastTitle,
		Description: settings.PodcastDescription,
		Author:      settings.PodcastAuthor,
		SiteURL:     siteURL,
		FeedURL:     feedURL,
		CoverURL:    coverURL,
		Language:    "zh-cn",
	}
}
