package httpiface

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"go-server/internal/domain/browser"
	"go-server/internal/domain/capture"
	"go-server/internal/infrastructure/browserregistry"
	"go-server/internal/interfaces/dto"
)

// firstNonEmpty returns the first non-empty string from the arguments.
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// browserHandlers wires the browser-executor HTTP endpoints: browser connection
// management plus the browser-data primitives (extract / screenshot /
// run_page_script / fetch_in_page) that forward commands to the extension.
type browserHandlers struct {
	deps Dependencies
}

// RegisterBrowserHandlers registers the browser endpoints on the protected group.
func RegisterBrowserHandlers(api *echo.Group, deps Dependencies) {
	h := &browserHandlers{deps: deps}

	api.GET("/browsers", h.list)
	api.POST("/browsers/register", h.register)
	api.POST("/browsers/kick", h.kick)
	api.POST("/browsers/ban", h.ban)
	api.POST("/browsers/unban", h.unban)
	api.POST("/browsers/pause", h.pause)
	api.POST("/browsers/resume", h.resume)
	api.POST("/browsers/delete", h.delete)

	api.POST("/extract", h.extract)
	api.POST("/screenshot", h.screenshot)
	api.POST("/run_page_script", h.runPageScript)
	api.POST("/fetch_in_page", h.fetchInPage)
	api.POST("/intercept", h.intercept)
	api.POST("/ui_action", h.uiAction)

	// Capture records (read-only history of stored extractions) and the
	// lightweight activity log for every on-demand capture action.
	api.GET("/captures/extract", h.listExtractCaptures)
	api.GET("/captures/logs", h.listCaptureLogs)
}

// listExtractCaptures returns the stored extraction history (metadata only).
func (h *browserHandlers) listExtractCaptures(c echo.Context) error {
	limit, offset := pageParams(c, 50)
	rows, total, err := h.deps.DB.ListExtractCache(limit, offset)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	items := make([]dto.ExtractRecord, 0, len(rows))
	for _, r := range rows {
		items = append(items, dto.ExtractRecord{
			URL:       r.URL,
			Title:     r.Title,
			Chars:     len([]rune(r.Markdown)),
			CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items, "total": total})
}

// send resolves the target browser, forwards one command, and maps transport /
// extension failures to the standard error responses. On failure it has already
// written the response and returns ok=false, so callers just `return nil`.
func (h *browserHandlers) send(c echo.Context, browserName string, req *capture.BrowserRequest) (*capture.BrowserResponse, error) {
	logger := h.deps.Logger

	connID, err := h.deps.WSManager.ResolveBrowserConnID(browserName)
	if err != nil {
		logger.Warn("Browser not found", zap.String("browser", browserName), zap.Error(err))
		_ = detailErr(c, http.StatusServiceUnavailable, err.Error())
		return nil, err
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), time.Duration(h.deps.Settings.APIExtractTimeout*float64(time.Second)))
	defer cancel()

	resp, err := h.deps.WSManager.SendMessage(ctx, req, connID)
	if err != nil {
		logger.Error("browser command failed", zap.String("command", req.Command), zap.Error(err))
		_ = detailErr(c, http.StatusGatewayTimeout, err.Error())
		return nil, err
	}
	if !resp.Success {
		extErr := errors.New(resp.Error)
		logger.Error("Browser extension returned error", zap.String("error", resp.Error))
		_ = detailErr(c, http.StatusBadGateway, "Browser extension error: "+resp.Error)
		return nil, extErr
	}
	return resp, nil
}

// --- browser connection management ---

func (h *browserHandlers) list(c echo.Context) error {
	regs := h.deps.BrowserRegistry.List()
	list := make([]browser.BrowserInfo, 0, len(regs))
	for _, reg := range regs {
		list = append(list, browser.BrowserInfo{
			ConnID: reg.ConnectID,
			Name:   reg.Name,
			Online: h.deps.WSManager.HasConnection(reg.ConnectID),
			Banned: reg.Banned,
			Paused: reg.Paused,
		})
	}
	return c.JSON(http.StatusOK, dto.BrowserListResponse{Browsers: list, Count: len(list)})
}

func (h *browserHandlers) register(c echo.Context) error {
	if !newAdminAuth(h.deps.Settings).browserRegistrationAllowed(c.Request()) {
		return detailErr(c, http.StatusUnauthorized, "missing or invalid API token")
	}

	var req dto.BrowserRegisterRequest
	if err := c.Bind(&req); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid request body")
	}

	reg, err := h.deps.BrowserRegistry.Register(req.ConnectID, req.Name)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, browserregistry.ErrBrowserRegistryConflict) {
			status = http.StatusConflict
		}
		h.deps.Logger.Warn("Browser registration failed", zap.Error(err))
		return detailErr(c, status, err.Error())
	}
	return c.JSON(http.StatusOK, dto.BrowserRegisterResponse{Success: true, Browser: reg})
}

func (h *browserHandlers) kick(c echo.Context) error {
	connID, ok := bindConnID(c)
	if !ok {
		return nil
	}
	if err := h.deps.WSManager.Kick(connID); err != nil {
		return detailErr(c, http.StatusNotFound, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *browserHandlers) ban(c echo.Context) error {
	connID, ok := bindConnID(c)
	if !ok {
		return nil
	}
	// Mark banned before disconnecting so an immediate reconnect attempt is rejected.
	if err := h.deps.BrowserRegistry.Ban(connID); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	_ = h.deps.WSManager.Kick(connID)
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *browserHandlers) unban(c echo.Context) error {
	connID, ok := bindConnID(c)
	if !ok {
		return nil
	}
	if err := h.deps.BrowserRegistry.Unban(connID); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *browserHandlers) pause(c echo.Context) error {
	connID, ok := bindConnID(c)
	if !ok {
		return nil
	}
	// Mark paused before disconnecting so a reconnect attempt is rejected.
	if err := h.deps.BrowserRegistry.Pause(connID); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	_ = h.deps.WSManager.Kick(connID)
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *browserHandlers) resume(c echo.Context) error {
	connID, ok := bindConnID(c)
	if !ok {
		return nil
	}
	if err := h.deps.BrowserRegistry.Resume(connID); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *browserHandlers) delete(c echo.Context) error {
	connID, ok := bindConnID(c)
	if !ok {
		return nil
	}
	err := h.deps.BrowserRegistry.RemoveOffline(connID, h.deps.WSManager.HasConnection)
	if errors.Is(err, browserregistry.ErrBrowserOnline) {
		return detailErr(c, http.StatusConflict, "设备已在线，请断开连接后再删除")
	}
	if err != nil {
		h.deps.Logger.Error("Failed to delete browser registration", zap.Error(err))
		return detailErr(c, http.StatusInternalServerError, "无法保存设备注册列表")
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

// bindConnID writes a bad-request response for malformed browser actions.
func bindConnID(c echo.Context) (string, bool) {
	var req struct {
		ConnID string `json:"conn_id"`
	}
	if err := c.Bind(&req); err != nil {
		_ = detailErr(c, http.StatusBadRequest, "Invalid request body")
		return "", false
	}
	id := strings.TrimSpace(req.ConnID)
	if id == "" {
		_ = detailErr(c, http.StatusBadRequest, "conn_id is required")
		return "", false
	}
	return id, true
}

// --- browser-data primitives ---

func (h *browserHandlers) extract(c echo.Context) error {
	var req dto.ExtractAPIRequest
	if err := c.Bind(&req); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid request body")
	}

	started := time.Now()

	// Read-through cache: return the stored extraction unless ?refresh=true.
	if !isTrue(c.QueryParam("refresh")) {
		if cached, err := h.deps.DB.GetExtractCache(req.URL); err == nil && cached != nil {
			chars := len([]rune(cached.Markdown))
			recordCapture(h.deps, "extract", req.URL, cached.Title, "success",
				fmt.Sprintf("提取网页正文（缓存）· %d 字符", chars), "", chars, started)
			return c.JSON(http.StatusOK, dto.ExtractAPIResponse{
				Success:  true,
				URL:      cached.URL,
				Title:    cached.Title,
				Markdown: cached.Markdown,
				Cached:   true,
			})
		}
	}

	resp, reqErr := h.send(c, req.Browser, &capture.BrowserRequest{
		Source:  "http_api",
		Action:  "mcp_request",
		Command: "extract",
		URL:     req.URL,
	})
	if reqErr != nil {
		recordCaptureError(h.deps, "extract", req.URL, "", reqErr.Error(), started)
		return nil
	}

	url := firstNonEmpty(resp.Result.URL, req.URL)
	title := firstNonEmpty(resp.Result.Title, resp.Result.Content.Title)
	markdown := resp.Result.Content.MarkdownContent()
	chars := len([]rune(markdown))

	// Cache keyed by the requested URL (req.URL) so the lookup above can hit even
	// when the page redirects to a different resolved URL. Only cache successful
	// extractions (non-empty markdown); skip failures so a later retry re-fetches.
	if markdown != "" {
		if err := h.deps.DB.SaveExtractCache(req.URL, title, markdown); err != nil {
			h.deps.Logger.Warn("failed to cache extract result", zap.String("url", req.URL), zap.Error(err))
		}
		recordCapture(h.deps, "extract", req.URL, firstNonEmpty(title, url), "success",
			captureCharSummary("extract", chars), "", chars, started)
	} else {
		recordCapture(h.deps, "extract", req.URL, firstNonEmpty(title, url), "error",
			"", "页面没有提取到正文", 0, started)
	}

	return c.JSON(http.StatusOK, dto.ExtractAPIResponse{
		Success:  true,
		URL:      url,
		Title:    title,
		Markdown: markdown,
		Cached:   false,
	})
}

func (h *browserHandlers) screenshot(c echo.Context) error {
	var req dto.ScreenshotAPIRequest
	if err := c.Bind(&req); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid request body")
	}

	started := time.Now()
	resp, reqErr := h.send(c, req.Browser, &capture.BrowserRequest{
		Source:   "http_api",
		Action:   "mcp_request",
		Command:  "capture",
		URL:      req.URL,
		FullPage: req.FullPage,
	})
	if reqErr != nil {
		recordCaptureError(h.deps, "screenshot", req.URL, "", reqErr.Error(), started)
		return nil
	}
	outURL := firstNonEmpty(resp.Result.URL, req.URL)
	recordCapture(h.deps, "screenshot", req.URL, resp.Result.Title, "success",
		captureActionLabel("screenshot")+"成功", "", 0, started)
	return c.JSON(http.StatusOK, dto.ScreenshotAPIResponse{
		Success:   true,
		URL:       outURL,
		ImageData: resp.Result.ImageData,
	})
}

// runPageScript runs the extension's whitelisted page-script primitive (plan §4.1).
func (h *browserHandlers) runPageScript(c echo.Context) error {
	var req dto.RunPageScriptAPIRequest
	if err := c.Bind(&req); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid request body")
	}
	if req.URL == "" || req.Script == "" {
		return detailErr(c, http.StatusBadRequest, "url and script are required")
	}

	started := time.Now()
	resp, reqErr := h.send(c, req.Browser, &capture.BrowserRequest{
		Source:   "http_api",
		Action:   "mcp_request",
		Command:  "runPageScript",
		URL:      req.URL,
		Visible:  req.Visible,
		CloseTab: true,
		Params: map[string]any{
			"script": req.Script,
			"params": req.Params,
		},
	})
	if reqErr != nil {
		recordCaptureError(h.deps, "page_script", req.URL, req.Script, reqErr.Error(), started)
		return nil
	}
	recordCapture(h.deps, "page_script", req.URL, req.Script, "success",
		fmt.Sprintf("页面脚本 %s 抓取成功", req.Script), "", 0, started)
	return c.JSON(http.StatusOK, dto.RunPageScriptAPIResponse{
		Success: true,
		URL:     firstNonEmpty(resp.Result.URL, req.URL),
		JSON:    resp.Result.JSON,
		Text:    resp.Result.Text,
	})
}

// fetchInPage runs the extension's in-page fetch primitive (plan §4.2): the
// request runs in the page MAIN world with its cookies/origin.
func (h *browserHandlers) fetchInPage(c echo.Context) error {
	var req dto.FetchInPageAPIRequest
	if err := c.Bind(&req); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid request body")
	}
	if req.URL == "" {
		return detailErr(c, http.StatusBadRequest, "url is required")
	}

	params := map[string]any{}
	if req.RequestURL != "" {
		params["requestUrl"] = req.RequestURL
	}
	if req.Method != "" {
		params["method"] = req.Method
	}
	if len(req.Headers) > 0 {
		params["headers"] = req.Headers
	}
	if req.Body != "" {
		params["body"] = req.Body
	}
	if req.Credentials != "" {
		params["credentials"] = req.Credentials
	}

	started := time.Now()
	target := firstNonEmpty(req.RequestURL, req.URL)
	resp, reqErr := h.send(c, req.Browser, &capture.BrowserRequest{
		Source:   "http_api",
		Action:   "mcp_request",
		Command:  "fetchInPage",
		URL:      req.URL,
		Visible:  req.Visible,
		CloseTab: true,
		Params:   params,
	})
	if reqErr != nil {
		recordCaptureError(h.deps, "fetch_api", target, "", reqErr.Error(), started)
		return nil
	}

	status := 0
	if resp.Result.JSON != nil {
		if s, ok := resp.Result.JSON["status"].(float64); ok {
			status = int(s)
		}
	}
	chars := len([]rune(resp.Result.Text))
	recordCapture(h.deps, "fetch_api", target, "", "success",
		fmt.Sprintf("页面内请求 HTTP %d · %d 字符", status, chars), "", chars, started)
	return c.JSON(http.StatusOK, dto.FetchInPageAPIResponse{
		Success: true,
		URL:     firstNonEmpty(resp.Result.URL, req.RequestURL, req.URL),
		Status:  status,
		Text:    resp.Result.Text,
	})
}

// intercept drives the early-injected capture primitive (plan §4.3). The
// extension only records what the page itself requested — patterns select which
// URLs to keep, and the bodies are returned verbatim for server-side parsing.
func (h *browserHandlers) intercept(c echo.Context) error {
	var req dto.InterceptAPIRequest
	if err := c.Bind(&req); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid request body")
	}
	if req.URL == "" {
		return detailErr(c, http.StatusBadRequest, "url is required")
	}

	params := map[string]any{}
	if len(req.Patterns) > 0 {
		params["patterns"] = req.Patterns
	}
	if req.WaitForRequest {
		params["waitForRequest"] = true
	}
	if req.TimeoutMs > 0 {
		params["timeoutMs"] = req.TimeoutMs
	}
	if req.SettleMs > 0 {
		params["settleMs"] = req.SettleMs
	}
	if req.ScrollRounds != nil {
		params["scrollRounds"] = *req.ScrollRounds
	}
	if req.ScrollDelayMs > 0 {
		params["scrollDelayMs"] = req.ScrollDelayMs
	}
	if req.MaxCaptures > 0 {
		params["maxCaptures"] = req.MaxCaptures
	}
	if req.IncludeBodies != nil {
		params["includeBodies"] = *req.IncludeBodies
	}
	if req.MaxBodyBytes > 0 {
		params["maxBodyBytes"] = req.MaxBodyBytes
	}
	if req.ExactHost {
		params["exactHost"] = true
	}
	if req.UnregisterAfter {
		params["unregisterAfter"] = true
	}

	started := time.Now()
	resp, reqErr := h.send(c, req.Browser, &capture.BrowserRequest{
		Source:   "http_api",
		Action:   "mcp_request",
		Command:  "intercept",
		URL:      req.URL,
		Visible:  req.Visible,
		CloseTab: true,
		Params:   params,
	})
	if reqErr != nil {
		recordCaptureError(h.deps, "intercept", req.URL, "", reqErr.Error(), started)
		return nil
	}

	items := toCapturedRecords(resp.Result.Items)
	recordCapture(h.deps, "intercept", req.URL, resp.Result.Title, "success",
		fmt.Sprintf("拦截网页响应 · %d 条", len(items)), "", len(items), started)
	out := dto.InterceptAPIResponse{
		Success: true,
		URL:     firstNonEmpty(resp.Result.URL, req.URL),
		Matched: len(items),
		Items:   items,
	}

	if req.Dump {
		name := req.DumpName
		if name == "" {
			name = "intercept"
		}
		path, err := writeRawDump(name, map[string]any{
			"kind":        "intercept",
			"url":         req.URL,
			"captured_at": time.Now().UTC().Format(time.RFC3339),
			"matched":     len(items),
			"items":       items,
		})
		if err != nil {
			h.deps.Logger.Warn("failed to write raw dump", zap.Error(err))
		} else {
			out.DumpPath = path
		}
	}

	return c.JSON(http.StatusOK, out)
}

// uiAction performs one minimal DOM action on a real page and optionally waits
// for the request it triggers. Deep links are preferred; this is the fallback
// for date pickers / dimension tabs / "load more" that have no URL form.
func (h *browserHandlers) uiAction(c echo.Context) error {
	var req dto.UIActionAPIRequest
	if err := c.Bind(&req); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid request body")
	}
	if req.URL == "" {
		return detailErr(c, http.StatusBadRequest, "url is required")
	}
	if req.Action == "" {
		req.Action = "click"
	}
	if req.Selector == "" && req.Text == "" {
		return detailErr(c, http.StatusBadRequest, "selector or text is required")
	}

	params := map[string]any{
		"action":   req.Action,
		"selector": req.Selector,
		"text":     req.Text,
		"value":    req.Value,
	}
	if req.WaitForRequest {
		params["waitForRequest"] = true
	}
	if len(req.Patterns) > 0 {
		params["patterns"] = req.Patterns
	}
	if req.URLIncludes != "" {
		params["urlIncludes"] = req.URLIncludes
	}
	if req.TimeoutMs > 0 {
		params["timeoutMs"] = req.TimeoutMs
	}
	if req.SettleMs > 0 {
		params["settleMs"] = req.SettleMs
	}
	if req.MaxCaptures > 0 {
		params["maxCaptures"] = req.MaxCaptures
	}
	if req.IncludeBodies != nil {
		params["includeBodies"] = *req.IncludeBodies
	}
	if req.MaxBodyBytes > 0 {
		params["maxBodyBytes"] = req.MaxBodyBytes
	}
	if req.ExactHost != nil {
		params["exactHost"] = *req.ExactHost
	}

	started := time.Now()
	resp, reqErr := h.send(c, req.Browser, &capture.BrowserRequest{
		Source:   "http_api",
		Action:   "mcp_request",
		Command:  "uiAction",
		URL:      req.URL,
		Visible:  req.Visible,
		CloseTab: true,
		Params:   params,
	})
	if reqErr != nil {
		recordCaptureError(h.deps, "ui_action", req.URL, "", reqErr.Error(), started)
		return nil
	}

	items := toCapturedRecords(resp.Result.Items)
	recordCapture(h.deps, "ui_action", req.URL, resp.Result.Title, "success",
		fmt.Sprintf("页面交互 %s · 捕获 %d 条", req.Action, len(items)), "", len(items), started)
	out := dto.UIActionAPIResponse{
		Success: true,
		URL:     firstNonEmpty(resp.Result.URL, req.URL),
		Action:  req.Action,
		Matched: len(items),
		Items:   items,
	}

	if req.Dump {
		name := req.DumpName
		if name == "" {
			name = "ui_action"
		}
		path, err := writeRawDump(name, map[string]any{
			"kind":        "ui_action",
			"url":         req.URL,
			"action":      req.Action,
			"captured_at": time.Now().UTC().Format(time.RFC3339),
			"matched":     len(items),
			"items":       items,
		})
		if err != nil {
			h.deps.Logger.Warn("failed to write raw dump", zap.Error(err))
		} else {
			out.DumpPath = path
		}
	}

	return c.JSON(http.StatusOK, out)
}

// toCapturedRecords converts the extension's generic []any items into the
// typed response shape. Unknown/missing fields are tolerated.
func toCapturedRecords(items []any) []dto.CapturedRecord {
	out := make([]dto.CapturedRecord, 0, len(items))
	for _, raw := range items {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		rec := dto.CapturedRecord{}
		if s, ok := m["url"].(string); ok {
			rec.URL = s
		}
		if n, ok := m["status"].(float64); ok {
			rec.Status = int(n)
		}
		if s, ok := m["method"].(string); ok {
			rec.Method = s
		}
		if s, ok := m["body"].(string); ok {
			rec.Body = s
		}
		if n, ok := m["bodyBytes"].(float64); ok {
			rec.BodyBytes = int(n)
		}
		if b, ok := m["bodyTruncated"].(bool); ok {
			rec.BodyTruncated = b
		}
		if n, ok := m["ts"].(float64); ok {
			rec.TS = n
		}
		out = append(out, rec)
	}
	return out
}
