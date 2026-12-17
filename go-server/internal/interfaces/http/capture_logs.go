package httpiface

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"go-server/internal/infrastructure/sqlite"
)

// recordCapture writes one metadata-only activity entry for an on-demand
// browser capture (page extract, screenshot, platform adapter, page script).
// Logging is best-effort: failures are reported through the server logger and
// never affect the capture response.
func recordCapture(deps Dependencies, action, target, title, status, summary, errMsg string, count int, started time.Time) {
	if deps.DB == nil {
		return
	}
	entry := sqlite.CaptureLog{
		Action:       strings.TrimSpace(action),
		Target:       sanitizeCaptureTarget(target),
		Title:        truncateRunes(strings.TrimSpace(title), 200),
		Status:       status,
		Summary:      truncateRunes(strings.TrimSpace(summary), 500),
		Count:        count,
		ErrorMessage: truncateRunes(strings.TrimSpace(errMsg), 500),
		DurationMS:   time.Since(started).Milliseconds(),
		CreatedAt:    time.Now().UTC(),
	}
	if err := deps.DB.InsertCaptureLog(entry); err != nil && deps.Logger != nil {
		deps.Logger.Warn("failed to record capture log", zap.String("action", action), zap.Error(err))
	}
}

// recordCaptureError is the common failure path: the action name becomes the
// summary prefix so the log stays readable even when the error is short.
func recordCaptureError(deps Dependencies, action, target, title, errMsg string, started time.Time) {
	recordCapture(deps, action, target, title, "error", "", errMsg, 0, started)
}

// captureActionLabel is kept on the server side for summaries so the API is
// readable without the desktop UI.
func captureActionLabel(action string) string {
	switch action {
	case "extract":
		return "提取网页正文"
	case "screenshot":
		return "网页截图"
	case "page_script":
		return "页面脚本抓取"
	case "fetch_api":
		return "页面内请求"
	case "intercept":
		return "网络响应拦截"
	case "ui_action":
		return "页面交互抓取"
	case "twitter_search":
		return "X 搜索"
	case "twitter_timeline":
		return "X 时间线"
	case "twitter_likes":
		return "X 喜欢"
	case "reddit_thread":
		return "Reddit 帖子"
	case "reddit_subreddit":
		return "Reddit 版块"
	case "reddit_search":
		return "Reddit 搜索"
	case "xhs_note":
		return "小红书笔记"
	case "xhs_search":
		return "小红书搜索"
	case "xhs_user_notes":
		return "小红书用户笔记"
	}
	return action
}

func captureCharSummary(action string, chars int) string {
	return fmt.Sprintf("%s成功 · %d 字符", captureActionLabel(action), chars)
}

func captureCountSummary(action string, count int) string {
	return fmt.Sprintf("%s成功 · %d 条", captureActionLabel(action), count)
}

// sanitizeCaptureTarget removes UI credentials and strips secret-looking query
// parameters from URL targets. Non-URL targets (search keywords) are only
// trimmed and length-limited.
func sanitizeCaptureTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return truncateRunes(raw, 500)
	}
	u.User = nil
	if u.RawQuery != "" {
		q := u.Query()
		changed := false
		for key := range q {
			if isSecretQueryKey(key) {
				q.Set(key, "redacted")
				changed = true
			}
		}
		if changed {
			u.RawQuery = q.Encode()
		}
	}
	return truncateRunes(u.String(), 500)
}

func isSecretQueryKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	for _, marker := range []string{"token", "secret", "password", "passwd", "api_key", "apikey", "key", "auth", "signature", "sig", "cookie", "session"} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}

// listCaptureLogs returns the recent on-demand capture activity log.
func (h *browserHandlers) listCaptureLogs(c echo.Context) error {
	limit, _ := pageParams(c, 50)
	if limit > 200 {
		limit = 200
	}
	rows, err := h.deps.DB.GetCaptureLogs(limit)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"items": rows})
}
