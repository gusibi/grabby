package httpiface

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	appai "go-server/internal/application/ai"
	"go-server/internal/application/podcast"
	"go-server/internal/application/render"
	"go-server/internal/application/scheduler"
	"go-server/internal/domain/ai"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/infrastructure/catalog"
	"go-server/internal/infrastructure/configimport"
	"go-server/internal/infrastructure/modeldiscovery"
	"go-server/internal/infrastructure/sqlite"
)

// AIHandlers encapsulates all AI HTTP handlers.
type AIHandlers struct {
	db             *sqlite.Database
	aiEngine       *appai.AIEngine
	dailyManager   *appai.AIDailyManager
	podcastManager *podcast.Manager
	catalog        *catalog.Service
	logger         *zap.Logger
	scheduler      *scheduler.Scheduler
}

// SetScheduler wires the scheduler so AI setting changes reload digest jobs live.
func (h *AIHandlers) SetScheduler(s *scheduler.Scheduler) { h.scheduler = s }

// NewAIHandlers creates a new AIHandlers instance.
func NewAIHandlers(db *sqlite.Database, aiEngine *appai.AIEngine, dailyManager *appai.AIDailyManager, podcastManager *podcast.Manager, catalogSvc *catalog.Service, logger *zap.Logger) *AIHandlers {
	return &AIHandlers{
		db:             db,
		aiEngine:       aiEngine,
		dailyManager:   dailyManager,
		podcastManager: podcastManager,
		catalog:        catalogSvc,
		logger:         logger,
	}
}

// aiErr writes the AI envelope error body `{"success":false,"error":...}`.
func aiErr(c echo.Context, code int, msg string) error {
	return c.JSON(code, map[string]any{"success": false, "error": msg})
}

// HandleQuality retrieves quality items filtering by AI scores.
func (h *AIHandlers) HandleQuality(c echo.Context) error {
	scoreMin := h.aiEngine.Settings().QualityThreshold
	if s, err := strconv.Atoi(c.QueryParam("score_min")); err == nil {
		scoreMin = s
	}

	days := 7
	if d, err := strconv.Atoi(c.QueryParam("days")); err == nil {
		days = d
	}

	limit := 20
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil {
		limit = l
	}

	var since time.Time
	if v := c.QueryParam("since"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			since = t
		}
	}

	items, nextCursor, err := h.db.GetScrapedItemsWithAI(item.AIItemsFilter{
		SubscriptionScope: subscriptionScope(c),
		AICategory:        c.QueryParam("category"),
		SourceCategory:    c.QueryParam("source_category"),
		SourceID:          c.QueryParam("source_id"),
		ContentType:       c.QueryParam("content_type"),
		ScoreMin:          scoreMin,
		Days:              days,
		Since:             since,
		Limit:             limit,
		Cursor:            c.QueryParam("cursor"),
		OmitContent:       !includeContentParam(c),
	})
	if err != nil {
		h.logger.Error("Failed to query quality items", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":     true,
		"items":       items,
		"next_cursor": nextCursor,
	})
}

// HandleCategories gets all AI semantic categories stats.
func (h *AIHandlers) HandleCategories(c echo.Context) error {
	stats, err := h.db.GetAICategories()
	if err != nil {
		h.logger.Error("Failed to query AI categories", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":    true,
		"categories": stats,
	})
}

// HandleItems gets items filtered by AI category.
func (h *AIHandlers) HandleItems(c echo.Context) error {
	scoreMin := 0
	if s, err := strconv.Atoi(c.QueryParam("score_min")); err == nil {
		scoreMin = s
	}

	limit := 20
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil {
		limit = l
	}

	items, nextCursor, err := h.db.GetScrapedItemsWithAI(item.AIItemsFilter{
		SubscriptionScope: subscriptionScope(c),
		AICategory:        c.QueryParam("category"),
		SourceCategory:    c.QueryParam("source_category"),
		SourceID:          c.QueryParam("source_id"),
		ScoreMin:          scoreMin,
		Limit:             limit,
		Cursor:            c.QueryParam("cursor"),
		OmitContent:       !includeContentParam(c),
	})
	if err != nil {
		h.logger.Error("Failed to query AI items", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":     true,
		"items":       items,
		"next_cursor": nextCursor,
	})
}

// HandleAnalysis retrieves details of an AI analysis for a specific item.
func (h *AIHandlers) HandleAnalysis(c echo.Context) error {
	itemID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return c.String(http.StatusBadRequest, "Invalid ID format")
	}

	analysis, err := h.db.GetAIAnalysis(itemID)
	if err != nil {
		h.logger.Error("Failed to query AI analysis", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}
	if analysis == nil {
		return aiErr(c, http.StatusNotFound, "Analysis not found")
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":  true,
		"analysis": analysis,
	})
}

// HandleDaily retrieves the AI Daily Report for a date and type.
func (h *AIHandlers) HandleDaily(c echo.Context) error {
	dateStr := c.QueryParam("date")
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}
	reportType := c.QueryParam("type")
	if reportType == "" {
		reportType = "daily"
	}

	report, err := h.db.GetAIDailyReport(dateStr, reportType)
	if err != nil {
		h.logger.Error("Failed to query daily report", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	if report == nil {
		return c.JSON(http.StatusOK, map[string]any{
			"success":     true,
			"report_date": dateStr,
			"report_type": reportType,
		})
	}

	// Older reports are stored as Markdown prose, newer ones as a JSON document
	// with per-section items. Support both instead of rejecting the Markdown
	// ones with a 500.
	var content map[string]any
	if err := json.Unmarshal([]byte(report.Content), &content); err != nil {
		content = map[string]any{
			"format":  "markdown",
			"content": report.Content,
		}
	} else {
		content["format"] = "json"
	}

	// Markdown reports get a server-rendered, sanitized HTML body so the
	// desktop reader (and a future native client) does not need its own
	// Markdown/HTML renderer.
	if format, _ := content["format"].(string); format == "markdown" {
		if text, ok := content["content"].(string); ok {
			content["html_content"] = render.Render(text)
		}
	}

	content["success"] = true
	content["id"] = report.ID
	content["report_date"] = report.ReportDate
	content["report_type"] = report.ReportType
	content["total_items"] = report.TotalItems
	content["quality_items"] = report.QualityItems
	content["categories_summary"] = report.CategoriesSummary
	content["model_used"] = report.ModelUsed
	content["generated_at"] = report.GeneratedAt
	content["podcast_script"] = report.PodcastScript
	content["audio_path"] = report.AudioPath
	content["audio_url"] = report.AudioURL
	content["audio_bytes"] = report.AudioBytes
	content["audio_duration"] = report.AudioDuration
	content["tts_provider"] = report.TTSProvider
	content["tts_voice"] = report.TTSVoice
	content["r2_report_url"] = report.R2ReportURL
	if report.PublishedAt != nil {
		content["published_at"] = report.PublishedAt
	}

	return c.JSON(http.StatusOK, content)
}

// HandleDailyList retrieves a list of recent daily reports.
func (h *AIHandlers) HandleDailyList(c echo.Context) error {
	limit := 10
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil {
		limit = l
	}

	reports, err := h.db.GetAIDailyReports(limit, c.QueryParam("type"))
	if err != nil {
		h.logger.Error("Failed to query daily reports list", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"reports": reports,
	})
}

// HandleDailyGenerate manually triggers a daily report generation.
func (h *AIHandlers) HandleDailyGenerate(c echo.Context) error {
	var req struct {
		Date       string `json:"date"`
		ReportType string `json:"report_type"`
	}
	_ = c.Bind(&req)

	if req.Date == "" {
		req.Date = c.QueryParam("date")
	}
	if req.Date == "" {
		req.Date = time.Now().Format("2006-01-02")
	}
	if req.ReportType == "" {
		req.ReportType = "daily"
	}

	go func() {
		ctx := context.Background()
		var genErr error

		if req.ReportType == "morning" || req.ReportType == "evening" {
			settings := h.aiEngine.Settings()
			targetDate, err := time.ParseInLocation("2006-01-02", req.Date, time.Local)
			if err != nil {
				targetDate = time.Now()
			}
			var start, end time.Time

			if req.ReportType == "morning" {
				mt := settings.MorningReportTime
				if mt == "" {
					mt = "08:30"
				}
				var hour, min int
				fmt.Sscanf(mt[:2], "%d", &hour)
				if len(mt) >= 5 {
					fmt.Sscanf(mt[3:5], "%d", &min)
				}
				end = time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), hour, min, 0, 0, targetDate.Location())
				start = end.Add(-24 * time.Hour)
			} else {
				et := settings.EveningReportTime
				if et == "" {
					et = "22:30"
				}
				var eHour, eMin int
				fmt.Sscanf(et[:2], "%d", &eHour)
				if len(et) >= 5 {
					fmt.Sscanf(et[3:5], "%d", &eMin)
				}
				end = time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), eHour, eMin, 0, 0, targetDate.Location())
				start = end.Add(-14 * time.Hour)
			}

			_, genErr = h.dailyManager.GenerateRangedReport(ctx, req.Date, req.ReportType, start, end)
		} else {
			_, genErr = h.dailyManager.GenerateDailyReport(ctx, req.Date)
		}

		if genErr != nil {
			h.logger.Error("Async background generation failed", zap.String("date", req.Date), zap.String("type", req.ReportType), zap.Error(genErr))
		} else {
			h.logger.Info("Async background generation completed successfully", zap.String("date", req.Date), zap.String("type", req.ReportType))
		}
	}()

	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"message": "Report generation started in the background",
	})
}

// HandleDailyRSS generates an RSS 2.0 feed of recent daily reports.
func (h *AIHandlers) HandleDailyRSS(c echo.Context) error {
	limit := 20
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil && l > 0 {
		limit = l
	}

	reports, err := h.db.GetAIDailyReports(limit, "")
	if err != nil {
		h.logger.Error("Failed to query reports for RSS", zap.Error(err))
		return c.String(http.StatusInternalServerError, "Internal server error")
	}

	r := c.Request()
	baseURL := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		baseURL += "s"
	}
	baseURL += "://" + r.Host

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	buf.WriteString("\n")
	buf.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">`)
	buf.WriteString("\n<channel>\n")
	buf.WriteString("<title>Grabby AI 智能日报</title>\n")
	buf.WriteString("<link>" + xmlEscape(baseURL) + "</link>\n")
	buf.WriteString("<description>Grabby AI 自动生成的智能早晚报和日报 RSS 订阅</description>\n")
	buf.WriteString("<language>zh-cn</language>\n")
	if len(reports) > 0 {
		buf.WriteString("<lastBuildDate>" + reports[0].GeneratedAt.Format(time.RFC1123Z) + "</lastBuildDate>\n")
	}
	buf.WriteString(fmt.Sprintf(`<atom:link href="%s/open/api/ai/daily/rss" rel="self" type="application/rss+xml"/>`, baseURL))
	buf.WriteString("\n")

	for _, rpt := range reports {
		htmlContent := render.Render(rpt.Content)

		typeLabel := "日报"
		switch rpt.ReportType {
		case "morning":
			typeLabel = "早报"
		case "evening":
			typeLabel = "晚报"
		}

		link := fmt.Sprintf("%s/#daily?date=%s&type=%s", baseURL, rpt.ReportDate, rpt.ReportType)
		pubDate := rpt.GeneratedAt.Format(time.RFC1123Z)

		buf.WriteString("<item>\n")
		buf.WriteString("<title>" + xmlEscape(rpt.Title) + "</title>\n")
		buf.WriteString("<link>" + xmlEscape(link) + "</link>\n")
		buf.WriteString("<guid isPermaLink=\"false\">grabby-daily-" + xmlEscape(rpt.ReportDate) + "-" + xmlEscape(rpt.ReportType) + "</guid>\n")
		buf.WriteString("<pubDate>" + pubDate + "</pubDate>\n")
		buf.WriteString("<category>" + xmlEscape(typeLabel) + "</category>\n")
		buf.WriteString("<description>" + html.EscapeString(fmt.Sprintf("优质内容 %d 条 / 共处理 %d 条", rpt.QualityItems, rpt.TotalItems)) + "</description>\n")
		buf.WriteString("<content:encoded xmlns:content=\"http://purl.org/rss/1.0/modules/content/\">" + xmlCdata(htmlContent) + "</content:encoded>\n")
		buf.WriteString("</item>\n")
	}

	buf.WriteString("</channel>\n</rss>")

	c.Response().Header().Set("Cache-Control", "public, max-age=300")
	return c.Blob(http.StatusOK, "application/rss+xml; charset=utf-8", buf.Bytes())
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func xmlCdata(s string) string {
	s = strings.ReplaceAll(s, "]]>", "]]]]><![CDATA[>")
	return "<![CDATA[" + s + "]]>"
}

// HandleReanalyze reanalyzes an item synchronously.
func (h *AIHandlers) HandleReanalyze(c echo.Context) error {
	itemID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return c.String(http.StatusBadRequest, "Invalid ID format")
	}

	if err := h.aiEngine.AnalyzeItem(itemID); err != nil {
		h.logger.Error("Manual AI analysis failed", zap.Int64("item_id", itemID), zap.Error(err))
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}

	analysis, err := h.db.GetAIAnalysis(itemID)
	if err != nil {
		h.logger.Error("Failed to get updated analysis", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":  true,
		"analysis": analysis,
	})
}

// HandleTranslate translates the body blocks of a reader document. The blocks
// come from the client so each translated paragraph maps back to the paragraph
// it came from, even when the stored HTML differs from the plain text.
func (h *AIHandlers) HandleTranslate(c echo.Context) error {
	var req struct {
		ItemID         int64    `json:"item_id"`
		Title          string   `json:"title"`
		TargetLanguage string   `json:"target_language"`
		Blocks         []string `json:"blocks"`
	}
	if err := c.Bind(&req); err != nil {
		return aiErr(c, http.StatusBadRequest, "无效的请求体")
	}
	if len(req.Blocks) == 0 && strings.TrimSpace(req.Title) == "" {
		return aiErr(c, http.StatusBadRequest, "没有可翻译的正文")
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 4*time.Minute)
	defer cancel()
	result, err := h.aiEngine.TranslateText(ctx, req.Title, req.Blocks, req.TargetLanguage)
	if err != nil {
		h.logger.Warn("Reader translation failed", zap.Int64("item_id", req.ItemID), zap.Error(err))
		return aiErr(c, http.StatusBadGateway, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":      true,
		"title":        result.Title,
		"translations": result.Translations,
		"model_used":   result.ModelUsed,
	})
}

// HandleInterpret returns the structured AI brief for one archived item.
func (h *AIHandlers) HandleInterpret(c echo.Context) error {
	var req struct {
		ItemID int64 `json:"item_id"`
	}
	if err := c.Bind(&req); err != nil || req.ItemID <= 0 {
		return aiErr(c, http.StatusBadRequest, "缺少内容 ID")
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 2*time.Minute)
	defer cancel()
	result, err := h.aiEngine.InterpretItem(ctx, req.ItemID)
	if err != nil {
		h.logger.Warn("Reader interpretation failed", zap.Int64("item_id", req.ItemID), zap.Error(err))
		return aiErr(c, http.StatusBadGateway, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":        true,
		"interpretation": result,
		"model_used":     result.ModelUsed,
	})
}

// HandleChat streams an answer about one archived article as Server-Sent
// Events. The client sends the visible conversation, including the first
// "解读这篇文章" prompt, and receives {"delta":...} chunks then a final
// {"done":true,"model_used":...}.
func (h *AIHandlers) HandleChat(c echo.Context) error {
	var req struct {
		ItemID   int64               `json:"item_id"`
		Messages []appai.ChatMessage `json:"messages"`
	}
	if err := c.Bind(&req); err != nil {
		return aiErr(c, http.StatusBadRequest, "无效的请求体")
	}
	if req.ItemID <= 0 {
		return aiErr(c, http.StatusBadRequest, "缺少内容 ID")
	}

	hdr := c.Response().Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("Connection", "keep-alive")
	hdr.Set("X-Accel-Buffering", "no")
	c.Response().WriteHeader(http.StatusOK)

	send := func(v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(c.Response(), "data: %s\n\n", raw); err != nil {
			return err
		}
		c.Response().Flush()
		return nil
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Minute)
	defer cancel()
	model, err := h.aiEngine.ChatStream(ctx, req.ItemID, req.Messages, func(delta string) error {
		return send(map[string]string{"delta": delta})
	})
	if err != nil {
		if c.Request().Context().Err() != nil {
			return nil
		}
		h.logger.Warn("Reader chat failed", zap.Int64("item_id", req.ItemID), zap.Error(err))
		_ = send(map[string]any{"error": err.Error()})
		return nil
	}
	_ = send(map[string]any{"done": true, "model_used": model})
	return nil
}

// HandleStats returns AI processing pipeline statistics.
func (h *AIHandlers) HandleStats(c echo.Context) error {
	totalProcessed, err := h.db.CountAIAnalyses()
	if err != nil {
		h.logger.Error("Stats query failed", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	totalPending, err := h.db.CountUnprocessedAIItems()
	if err != nil {
		h.logger.Error("Stats query failed", zap.Error(err))
		return c.String(http.StatusInternalServerError, err.Error())
	}

	avgScore, _ := h.db.AverageAIQualityScore()

	return c.JSON(http.StatusOK, map[string]any{
		"success":         true,
		"total_processed": totalProcessed,
		"total_pending":   totalPending,
		"average_score":   avgScore,
		"queue_length":    h.aiEngine.QueueLength(),
	})
}

// HandleGetSettings retrieves the current AI settings.
func (h *AIHandlers) HandleGetSettings(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]any{
		"success":  true,
		"settings": h.aiEngine.Settings(),
	})
}

// HandleSaveSettings updates the AI settings.
func (h *AIHandlers) HandleSaveSettings(c echo.Context) error {
	var req ai.AISettings
	if err := c.Bind(&req); err != nil {
		h.logger.Error("Failed to decode settings request body", zap.Error(err))
		return c.JSON(http.StatusBadRequest, map[string]any{"error": "Invalid request body"})
	}

	if err := h.persistSettings(req); err != nil {
		h.logger.Error("Failed to save AI settings", zap.Error(err))
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

// persistSettings normalizes, stores and reloads one AI settings document. It is
// shared by the settings endpoint and the config importer. Digest jobs are
// re-registered here so schedule changes take effect without a restart.
func (h *AIHandlers) persistSettings(req ai.AISettings) error {
	if err := appai.PersistSettings(h.db, h.aiEngine, req); err != nil {
		return err
	}
	if h.scheduler != nil {
		h.scheduler.ReloadDigestJobs()
	}
	return nil
}

// HandleTestConnection tests the AI connection. When the request carries a
// draft `profile`, the test runs against that unsaved configuration without
// touching the database — this lets the settings UI verify a connection before
// the user commits it. Without a profile it falls back to the legacy behaviour
// of analysing a real scraped item with the saved engine settings.
func (h *AIHandlers) HandleTestConnection(c echo.Context) error {
	var testReq struct {
		Profile      *ai.AIProviderProfile `json:"profile"`
		Model        string                `json:"model"`
		SystemPrompt string                `json:"system_prompt"`
	}
	_ = c.Bind(&testReq)

	if testReq.Profile != nil {
		profile := *testReq.Profile
		// A profile may hold several models; the UI tests one concrete model.
		// Explicit `model` wins, otherwise the primary (first) model is used.
		if strings.TrimSpace(testReq.Model) != "" {
			profile.Model = testReq.Model
		}
		if strings.TrimSpace(profile.Model) == "" {
			if models := profile.EffectiveModels(); len(models) > 0 {
				profile.Model = models[0]
			}
		}
		if strings.TrimSpace(profile.Model) == "" {
			return aiErr(c, http.StatusBadRequest, "请先选择或填写模型 ID。")
		}
		analysis, latency, err := h.aiEngine.TestProfile(c.Request().Context(), profile, testReq.SystemPrompt)
		if err != nil {
			h.logger.Warn("Draft AI profile connection test failed", zap.Error(err))
			return aiErr(c, http.StatusBadGateway, err.Error())
		}
		return c.JSON(http.StatusOK, map[string]any{
			"success":    true,
			"item_title": "Grabby 连通性样本",
			"analysis":   analysis,
			"latency_ms": latency,
			"model_used": profile.Model,
		})
	}

	if !h.aiEngine.IsEnabled() {
		return aiErr(c, http.StatusBadRequest, "AI 引擎未启用，请先开启 '启用 AI 语义分析与评分' 开关并保存配置。")
	}

	items, err := h.db.GetUnanalyzedItems(1)
	var testItemID int64
	var testItemTitle string

	if err == nil && len(items) > 0 {
		testItemID = items[0].ID
		testItemTitle = items[0].Title
	} else {
		testItemID, testItemTitle, err = h.db.GetLatestScrapedItem()
		if err != nil {
			testItemID = 0
		}
	}

	if testItemID == 0 {
		h.logger.Info("No scraped items found in DB. Inserting mock item for AI test.")
		mockItem := item.ScrapedItem{
			SourceID:     "ai-test-source",
			OriginSource: "System Test",
			Title:        "测试文章 - 验证 AI 模型连通性",
			URL:          "https://example.com/ai-test-connection-mock-url",
			Summary:      "这是一篇用于验证 AI 接口与模型连通性的测试文章。",
			Content:      "今天我们在这里进行 Grabby AI 语义评估连通性的测试。系统将会尝试连接大语言模型并根据自定义的 System Prompt 对本正文进行分类打分。如果连接成功，您将在前端设置页面看到包含评分、分类和简短摘要的结果反馈。",
			Category:     "article",
		}

		_ = h.db.InsertSource(source.Source{
			ID:              "ai-test-source",
			Name:            "系统测试源",
			Type:            "api",
			URL:             "https://example.com/ai-test-connection-mock-url",
			Schedule:        "0 0 * * *",
			Enabled:         0,
			DefaultCategory: "auto",
			Config:          "{}",
		})

		if _, err = h.db.InsertScrapedItem(mockItem); err != nil {
			h.logger.Error("Failed to insert mock item for test", zap.Error(err))
			return aiErr(c, http.StatusInternalServerError, fmt.Sprintf("写入测试数据失败: %v", err))
		}

		testItemID, testItemTitle, err = h.db.GetScrapedItemByURL(mockItem.URL)
		if err != nil {
			testItemID = 0
		}
	}

	if testItemID == 0 {
		return aiErr(c, http.StatusInternalServerError, "无法创建或获取测试数据项，请手动添加数据源抓取部分内容后重试。")
	}

	h.logger.Info("Running synchronous AI test on item", zap.Int64("item_id", testItemID), zap.String("title", testItemTitle))

	if err := h.aiEngine.AnalyzeItem(testItemID); err != nil {
		h.logger.Error("AI test analysis failed", zap.Error(err))
		return aiErr(c, http.StatusInternalServerError, fmt.Sprintf("AI 接口连接失败: %v", err))
	}

	analysis, err := h.db.GetAIAnalysis(testItemID)
	if err != nil || analysis == nil {
		return aiErr(c, http.StatusInternalServerError, "AI 分析已执行，但读取结果记录失败。")
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":    true,
		"item_title": testItemTitle,
		"analysis":   analysis,
	})
}

// HandleStartEvaluation enqueues all unanalyzed items for processing.
func (h *AIHandlers) HandleStartEvaluation(c echo.Context) error {
	if !h.aiEngine.IsEnabled() {
		return aiErr(c, http.StatusBadRequest, "AI 引擎未启用，请先开启 AI 评估功能并保存配置。")
	}

	go h.aiEngine.RunBackfill()

	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"message": "AI 评测队列已启动，正在后台增量评估未分析的文章。",
	})
}

// HandleCatalog returns the normalized models.dev provider/model catalog. The
// settings UI uses it to replace the hand-maintained preset table; `refresh=1`
// forces a network refresh before responding.
func (h *AIHandlers) HandleCatalog(c echo.Context) error {
	if h.catalog == nil {
		return aiErr(c, http.StatusServiceUnavailable, "模型目录服务未初始化")
	}
	refresh := c.QueryParam("refresh") == "1" || strings.EqualFold(c.QueryParam("refresh"), "true")
	ctx, cancel := context.WithTimeout(c.Request().Context(), 60*time.Second)
	defer cancel()

	snapshot, err := h.catalog.Get(ctx, refresh)
	if err != nil {
		h.logger.Warn("AI catalog request failed", zap.Error(err))
		return aiErr(c, http.StatusBadGateway, "模型目录暂时不可用："+err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":    true,
		"source":     snapshot.Source,
		"fetched_at": snapshot.FetchedAt,
		"count":      len(snapshot.Providers),
		"providers":  snapshot.Providers,
	})
}

// HandleDiscoverModels lists the models exposed by a provider endpoint. The
// request may carry a draft provider/base_url/api_key (for an unsaved form) or
// a profile_id, in which case the saved key is reused so the user never has to
// paste it again.
func (h *AIHandlers) HandleDiscoverModels(c echo.Context) error {
	var req struct {
		Provider  string `json:"provider"`
		BaseURL   string `json:"base_url"`
		APIKey    string `json:"api_key"`
		ProfileID string `json:"profile_id"`
	}
	if err := c.Bind(&req); err != nil {
		return aiErr(c, http.StatusBadRequest, "无效的请求体")
	}

	provider := strings.TrimSpace(req.Provider)
	baseURL := strings.TrimSpace(req.BaseURL)
	apiKey := strings.TrimSpace(req.APIKey)

	if provider == "" || baseURL == "" || apiKey == "" {
		settings := h.aiEngine.Settings()
		profileID := strings.TrimSpace(req.ProfileID)
		if profileID == "" {
			profileID = settings.ActiveProfileID
		}
		for _, profile := range settings.Profiles {
			if profile.ID != profileID {
				continue
			}
			if provider == "" {
				provider = profile.Provider
			}
			if baseURL == "" {
				baseURL = profile.BaseURL
			}
			if apiKey == "" {
				apiKey = profile.APIKey
			}
			break
		}
	}

	if provider == "" {
		return aiErr(c, http.StatusBadRequest, "请先选择服务商")
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 40*time.Second)
	defer cancel()
	models, err := modeldiscovery.Discover(ctx, provider, baseURL, apiKey)
	if err != nil {
		h.logger.Warn("Model discovery failed",
			zap.String("provider", provider),
			zap.String("base_url", baseURL),
			zap.Error(err))
		return aiErr(c, http.StatusBadGateway, "获取模型列表失败："+err.Error())
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":  true,
		"provider": provider,
		"base_url": baseURL,
		"count":    len(models),
		"models":   models,
	})
}

// HandleUsage returns the token/latency aggregation for recent model calls.
func (h *AIHandlers) HandleUsage(c echo.Context) error {
	days := 7
	if value, err := strconv.Atoi(c.QueryParam("days")); err == nil && value > 0 {
		days = value
	}
	summary, err := h.db.GetAIUsageSummary(days)
	if err != nil {
		h.logger.Error("Failed to query AI usage", zap.Error(err))
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"summary": summary,
	})
}

// HandleImportConfig previews or applies provider configurations discovered in
// Claude Code, Codex, OpenCode and cc-switch. Source files are only read.
func (h *AIHandlers) HandleImportConfig(c echo.Context) error {
	var req struct {
		Source string `json:"source"`
		Apply  bool   `json:"apply"`
	}
	_ = c.Bind(&req)

	result := configimport.Import(req.Source)
	imported := 0

	if req.Apply && len(result.Connections) > 0 {
		settings := h.aiEngine.Settings()
		existing := make(map[string]struct{}, len(settings.Profiles))
		for _, profile := range settings.Profiles {
			existing[profileKey(profile)] = struct{}{}
		}

		firstImportedID := ""
		for i, connection := range result.Connections {
			profile := profileFromConnection(connection, len(settings.Profiles)+i+1)
			key := profileKey(profile)
			if _, ok := existing[key]; ok {
				continue
			}
			existing[key] = struct{}{}
			settings.Profiles = append(settings.Profiles, profile)
			if firstImportedID == "" {
				firstImportedID = profile.ID
			}
			imported++
		}

		if imported > 0 {
			// If the app is still on the generated placeholder profile, make
			// the first imported connection immediately usable.
			if settings.ActiveProfileID == "" || settings.ActiveProfileID == "default" || !profileExists(settings.Profiles, settings.ActiveProfileID) {
				settings.ActiveProfileID = firstImportedID
			}
			if err := h.persistSettings(settings); err != nil {
				h.logger.Error("Failed to apply imported AI config", zap.Error(err))
				return aiErr(c, http.StatusInternalServerError, err.Error())
			}
		}
	}

	// Never echo keys back to the client; the imported profiles already hold
	// them when apply=true.
	sanitized := make([]configimport.Connection, len(result.Connections))
	copy(sanitized, result.Connections)
	for i := range sanitized {
		sanitized[i].APIKey = ""
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":     true,
		"applied":     req.Apply,
		"imported":    imported,
		"sources":     result.Sources,
		"connections": sanitized,
	})
}

func profileKey(profile ai.AIProviderProfile) string {
	models := profile.EffectiveModels()
	return strings.ToLower(strings.Join([]string{
		strings.TrimSpace(profile.Provider),
		strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/"),
		strings.Join(models, ","),
	}, "|"))
}

func profileExists(profiles []ai.AIProviderProfile, id string) bool {
	for _, profile := range profiles {
		if profile.ID == id {
			return true
		}
	}
	return false
}

func profileFromConnection(connection configimport.Connection, index int) ai.AIProviderProfile {
	name := strings.TrimSpace(connection.Name)
	if name == "" {
		name = connection.SourceName
	}
	provider := strings.TrimSpace(connection.Provider)
	if provider == "" {
		provider = "custom"
	}
	models := append([]string(nil), connection.Models...)
	if len(models) == 0 && strings.TrimSpace(connection.Model) != "" {
		models = []string{strings.TrimSpace(connection.Model)}
	}
	primary := ""
	if len(models) > 0 {
		primary = models[0]
	}
	return ai.AIProviderProfile{
		ID:                fmt.Sprintf("import-%s-%d", sanitizeID(connection.Source), index),
		Name:              name,
		Provider:          provider,
		APIKey:            connection.APIKey,
		Model:             primary,
		Models:            models,
		BaseURL:           strings.TrimSpace(connection.BaseURL),
		Priority:          index,
		RequestsPerMinute: 10,
	}
}

func sanitizeID(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "config"
	}
	return b.String()
}

// HandleDailyAudio streams the locally generated podcast MP3 for a report.
func (h *AIHandlers) HandleDailyAudio(c echo.Context) error {
	dateStr := c.QueryParam("date")
	if dateStr == "" {
		dateStr = time.Now().Format("2006-01-02")
	}
	reportType := c.QueryParam("type")
	if reportType == "" {
		reportType = "daily"
	}
	report, err := h.db.GetAIDailyReport(dateStr, reportType)
	if err != nil {
		return c.String(http.StatusInternalServerError, err.Error())
	}
	if report == nil || report.AudioPath == "" {
		return aiErr(c, http.StatusNotFound, "Podcast audio not found for this report")
	}
	c.Response().Header().Set("Content-Type", "audio/mpeg")
	return c.File(report.AudioPath)
}

// HandlePodcastRSS serves an Apple Podcasts / RSS 2.0 + iTunes XML feed for generated daily podcasts.
func (h *AIHandlers) HandlePodcastRSS(c echo.Context) error {
	limit := 50
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil && l > 0 {
		limit = l
	}
	reports, err := h.db.GetAIDailyReports(limit, "")
	if err != nil {
		return c.String(http.StatusInternalServerError, err.Error())
	}

	r := c.Request()
	baseURL := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		baseURL += "s"
	}
	baseURL += "://" + r.Host

	st := ai.NormalizeAISettings(h.aiEngine.Settings())
	meta := podcast.PodcastMeta{
		Title:       st.PodcastTitle,
		Description: st.PodcastDescription,
		Author:      st.PodcastAuthor,
		SiteURL:     st.PodcastSiteURL,
		FeedURL:     baseURL + "/open/api/ai/podcast/rss",
		CoverURL:    st.PodcastCoverURL,
		Language:    "zh-cn",
	}
	if meta.SiteURL == "" {
		meta.SiteURL = baseURL
	}

	rssXML := podcast.BuildPodcastRSS(meta, reports, func(rep ai.AIDailyReport) string {
		if rep.AudioURL != "" {
			return rep.AudioURL
		}
		if rep.AudioPath != "" {
			return fmt.Sprintf("%s/open/api/ai/daily/audio?date=%s&type=%s", baseURL, rep.ReportDate, rep.ReportType)
		}
		return ""
	})

	c.Response().Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	return c.String(http.StatusOK, rssXML)
}

// HandlePodcastGenerate generates podcast audio for an existing daily report (and publishes to R2 if enabled).
func (h *AIHandlers) HandlePodcastGenerate(c echo.Context) error {
	if h.podcastManager == nil {
		return aiErr(c, http.StatusServiceUnavailable, "Podcast manager is not initialized")
	}
	var req struct {
		Date       string `json:"date"`
		ReportType string `json:"report_type"`
	}
	_ = c.Bind(&req)
	if req.Date == "" {
		req.Date = c.QueryParam("date")
	}
	if req.Date == "" {
		req.Date = time.Now().Format("2006-01-02")
	}
	if req.ReportType == "" {
		req.ReportType = "daily"
	}

	report, err := h.db.GetAIDailyReport(req.Date, req.ReportType)
	if err != nil {
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}
	if report == nil {
		return aiErr(c, http.StatusNotFound, "Daily report not found; generate the daily digest first")
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Minute)
	defer cancel()

	updated, err := h.podcastManager.GenerateForReport(ctx, report)
	if err != nil && (updated == nil || updated.AudioPath == "") {
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}

	resp := map[string]any{
		"success":        true,
		"report_date":    updated.ReportDate,
		"report_type":    updated.ReportType,
		"audio_path":     updated.AudioPath,
		"audio_url":      updated.AudioURL,
		"audio_bytes":    updated.AudioBytes,
		"audio_duration": updated.AudioDuration,
		"tts_provider":   updated.TTSProvider,
		"tts_voice":      updated.TTSVoice,
		"r2_report_url":  updated.R2ReportURL,
	}
	if err != nil {
		resp["warning"] = err.Error()
	}
	return c.JSON(http.StatusOK, resp)
}

// HandlePodcastPublish uploads a daily report, its audio, updated index.json, and podcast.xml to Cloudflare R2.
func (h *AIHandlers) HandlePodcastPublish(c echo.Context) error {
	if h.podcastManager == nil {
		return aiErr(c, http.StatusServiceUnavailable, "Podcast manager is not initialized")
	}
	var req struct {
		Date       string `json:"date"`
		ReportType string `json:"report_type"`
	}
	_ = c.Bind(&req)
	if req.Date == "" {
		req.Date = c.QueryParam("date")
	}
	if req.Date == "" {
		req.Date = time.Now().Format("2006-01-02")
	}
	if req.ReportType == "" {
		req.ReportType = "daily"
	}

	report, err := h.db.GetAIDailyReport(req.Date, req.ReportType)
	if err != nil {
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}
	if report == nil {
		return aiErr(c, http.StatusNotFound, "Daily report not found")
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 3*time.Minute)
	defer cancel()

	index, err := h.podcastManager.PublishToR2(ctx, report)
	if err != nil {
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":       true,
		"indexed_count": len(index.Episodes),
		"feed_url":      index.Podcast.FeedURL,
		"site_url":      index.Podcast.SiteURL,
		"r2_report_url": report.R2ReportURL,
		"audio_url":     report.AudioURL,
	})
}

// HandleTestTTS tests the configured (or submitted) TTS provider by synthesizing a short sample.
func (h *AIHandlers) HandleTestTTS(c echo.Context) error {
	if h.podcastManager == nil {
		return aiErr(c, http.StatusServiceUnavailable, "Podcast manager is not initialized")
	}
	st := h.aiEngine.Settings()
	var req ai.AISettings
	if err := c.Bind(&req); err == nil && (req.TTSProvider != "" || req.TTSAPIKey != "" || req.TTSVoice != "") {
		st.TTSProvider = req.TTSProvider
		st.TTSBaseURL = req.TTSBaseURL
		st.TTSAPIKey = req.TTSAPIKey
		st.TTSModel = req.TTSModel
		st.TTSVoice = req.TTSVoice
		st.TTSStylePrompt = req.TTSStylePrompt
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 45*time.Second)
	defer cancel()

	res, err := h.podcastManager.TestTTS(ctx, st)
	if err != nil {
		return aiErr(c, http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":          true,
		"provider":         res.Provider,
		"voice":            res.Voice,
		"audio_bytes":      len(res.Audio),
		"duration_seconds": res.DurationSeconds,
	})
}

// HandleTestR2 verifies Cloudflare R2 credentials and bucket reachability.
func (h *AIHandlers) HandleTestR2(c echo.Context) error {
	if h.podcastManager == nil {
		return aiErr(c, http.StatusServiceUnavailable, "Podcast manager is not initialized")
	}
	st := h.aiEngine.Settings()
	var req ai.AISettings
	if err := c.Bind(&req); err == nil && (req.R2AccountID != "" || req.R2BucketName != "") {
		st.R2AccountID = req.R2AccountID
		st.R2AccessKeyID = req.R2AccessKeyID
		st.R2SecretAccessKey = req.R2SecretAccessKey
		st.R2BucketName = req.R2BucketName
		st.R2PublicBaseURL = req.R2PublicBaseURL
		st.R2Prefix = req.R2Prefix
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 20*time.Second)
	defer cancel()

	if err := h.podcastManager.TestR2(ctx, st); err != nil {
		return aiErr(c, http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"message": "Cloudflare R2 bucket connection verified",
	})
}

// HandleTaskLogs returns persisted execution logs for daily reports, TTS podcast generation,
// Cloudflare R2 publishing, and ASR audio transcription.
func (h *AIHandlers) HandleTaskLogs(c echo.Context) error {
	taskType := c.QueryParam("type")
	limit := 50
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil && l > 0 {
		limit = l
	}
	var targets []string
	if date := c.QueryParam("date"); date != "" {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return aiErr(c, http.StatusBadRequest, "Invalid report date")
		}
		typ := c.QueryParam("report_type")
		switch typ {
		case "daily", "morning", "evening":
			targets = []string{date + " · " + typ, podcast.EpisodeSlug(date, typ)}
		default:
			return aiErr(c, http.StatusBadRequest, "Invalid report type")
		}
	}
	logs, err := h.db.GetTaskLogs(taskType, targets, limit)
	if err != nil {
		return aiErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"logs":    logs,
	})
}

// RegisterAIHandlers wires the AI read/generate/settings endpoints.
func RegisterAIHandlers(openAPI, api *echo.Group, deps Dependencies) {
	h := NewAIHandlers(deps.DB, deps.AIEngine, deps.DailyManager, deps.PodcastManager, deps.Catalog, deps.Logger)
	h.SetScheduler(deps.Scheduler)
	openAPI.GET("/ai/quality", h.HandleQuality)
	openAPI.GET("/ai/categories", h.HandleCategories)
	openAPI.GET("/ai/items", h.HandleItems)
	openAPI.GET("/ai/analysis/:id", h.HandleAnalysis)
	openAPI.GET("/ai/daily", h.HandleDaily)
	openAPI.GET("/ai/daily/list", h.HandleDailyList)
	openAPI.GET("/ai/daily/rss", h.HandleDailyRSS)
	openAPI.GET("/ai/daily/audio", h.HandleDailyAudio)
	openAPI.GET("/ai/podcast/rss", h.HandlePodcastRSS)
	openAPI.GET("/ai/task-logs", h.HandleTaskLogs)
	openAPI.GET("/ai/stats", h.HandleStats)

	api.GET("/ai/task-logs", h.HandleTaskLogs)

	api.GET("/ai/catalog", h.HandleCatalog)
	api.POST("/ai/models/discover", h.HandleDiscoverModels)
	api.POST("/ai/import", h.HandleImportConfig)
	api.GET("/ai/usage", h.HandleUsage)
	api.POST("/ai/daily/generate", h.HandleDailyGenerate)
	api.POST("/ai/daily/podcast/generate", h.HandlePodcastGenerate)
	api.POST("/ai/daily/podcast/publish", h.HandlePodcastPublish)
	api.POST("/ai/tts/test", h.HandleTestTTS)
	api.POST("/ai/r2/test", h.HandleTestR2)
	api.POST("/ai/reanalyze/:id", h.HandleReanalyze)
	api.POST("/ai/translate", h.HandleTranslate)
	api.POST("/ai/interpret", h.HandleInterpret)
	api.POST("/ai/chat", h.HandleChat)
	api.GET("/ai/settings", h.HandleGetSettings)
	api.POST("/ai/settings", h.HandleSaveSettings)
	api.POST("/ai/test", h.HandleTestConnection)
	api.POST("/ai/start_eval", h.HandleStartEvaluation)
}
