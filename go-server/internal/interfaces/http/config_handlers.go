package httpiface

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	appai "go-server/internal/application/ai"
	"go-server/internal/application/backup"
	"go-server/internal/domain/ai"
	"go-server/internal/domain/source"
)

// configHandlers exposes the configuration backup/restore endpoints.
type configHandlers struct {
	deps Dependencies
}

// RegisterConfigHandlers wires export/import of the user-level configuration
// and of the content-source catalog.
func RegisterConfigHandlers(api *echo.Group, deps Dependencies) {
	h := &configHandlers{deps: deps}
	api.GET("/config/export", h.exportConfig)
	api.POST("/config/import", h.importConfig)
	api.GET("/sources/export", h.exportSources)
	api.POST("/sources/import", h.importSources)
}

type pluginImportResult struct {
	Installed int
	Skipped   int
	Warnings  []string
}

// applyImportedPlugins installs plugin code bundled with an export. Existing
// plugins are never overwritten: a local version may be newer or patched.
func (h *configHandlers) applyImportedPlugins(plugins []backup.PluginConfig) pluginImportResult {
	var result pluginImportResult
	if len(plugins) == 0 {
		return result
	}
	if h.deps.PluginManager == nil {
		result.Skipped = len(plugins)
		result.Warnings = append(result.Warnings, "当前版本没有插件管理器，已跳过 JS 插件导入")
		return result
	}
	existing := make(map[string]struct{})
	for _, info := range h.deps.PluginManager.List() {
		existing[strings.ToLower(info.Type)] = struct{}{}
	}
	for _, entry := range plugins {
		typ := strings.ToLower(strings.TrimSpace(entry.Type))
		if _, ok := existing[typ]; ok {
			code, _, _ := h.deps.PluginManager.GetCode(typ)
			if strings.TrimSpace(code) != strings.TrimSpace(entry.Code) {
				result.Warnings = append(result.Warnings, fmt.Sprintf("已存在插件 %q，保留本机版本，未覆盖", typ))
			}
			result.Skipped++
			continue
		}
		info, err := h.deps.PluginManager.Install(entry.FileName, entry.Code, entry.Enabled)
		if err != nil {
			result.Skipped++
			result.Warnings = append(result.Warnings, fmt.Sprintf("导入插件 %q 失败：%v", typ, err))
			continue
		}
		existing[strings.ToLower(info.Type)] = struct{}{}
		result.Installed++
	}
	return result
}

// pluginsForSources collects the JS code of installed plugins used by the
// exported sources. Non-plugin sources are ignored.
func (h *configHandlers) pluginsForSources(sources []source.Source) []backup.PluginConfig {
	if h.deps.PluginManager == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var plugins []backup.PluginConfig
	for _, src := range sources {
		typ := strings.ToLower(strings.TrimSpace(src.Type))
		if typ == "" {
			continue
		}
		if _, ok := seen[typ]; ok {
			continue
		}
		seen[typ] = struct{}{}
		code, info, err := h.deps.PluginManager.GetCode(typ)
		if err != nil || info == nil {
			continue
		}
		plugins = append(plugins, backup.PluginConfig{
			Type:     info.Type,
			FileName: info.FileName,
			Enabled:  info.Enabled,
			Code:     code,
		})
	}
	return plugins
}

func readImportBody(c echo.Context) ([]byte, error) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Response(), c.Request().Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("读取上传文件失败：%w", err)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("请求体为空")
	}
	return body, nil
}

// exportConfig downloads one JSON document with the AI settings and sources.
func (h *configHandlers) exportConfig(c echo.Context) error {
	sources, err := h.deps.DB.GetSources()
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}

	var settings ai.AISettings
	if h.deps.AIEngine != nil {
		settings = h.deps.AIEngine.Settings()
	}
	doc := backup.Build(settings, sources)
	doc.Plugins = h.pluginsForSources(sources)
	raw, err := backup.Encode(doc)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}

	filename := fmt.Sprintf("grabby-config-%s.json", time.Now().Format("20060102-150405"))
	c.Response().Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.Blob(http.StatusOK, "application/json; charset=utf-8", raw)
}

// importConfig restores a previously exported document. The body may be the
// document itself (curl -d @grabby-config.json) or an envelope with `data` plus
// `include_ai` / `include_sources` flags.
func (h *configHandlers) importConfig(c echo.Context) error {
	body, err := readImportBody(c)
	if err != nil {
		return detailErr(c, http.StatusBadRequest, err.Error())
	}

	// The envelope's flags share no keys with Document, so a direct document
	// simply fails the typed decode and is used as-is below.
	var envelope struct {
		Data           json.RawMessage `json:"data"`
		IncludeAI      *bool           `json:"include_ai"`
		IncludeSources *bool           `json:"include_sources"`
	}
	raw := body
	if err := json.Unmarshal(body, &envelope); err == nil && len(envelope.Data) > 0 {
		raw = envelope.Data
	}

	doc, err := backup.Parse(raw)
	if err != nil {
		return detailErr(c, http.StatusBadRequest, err.Error())
	}

	opts := backup.Options{ImportAI: true, ImportSources: true}
	if envelope.IncludeAI != nil {
		opts.ImportAI = *envelope.IncludeAI
	}
	if envelope.IncludeSources != nil {
		opts.ImportSources = *envelope.IncludeSources
	}

	var reloader appai.SettingsReloader
	if h.deps.AIEngine != nil {
		reloader = h.deps.AIEngine
	}
	pluginResult := pluginImportResult{}
	if opts.ImportSources {
		pluginResult = h.applyImportedPlugins(doc.Plugins)
	}

	result, err := backup.Apply(h.deps.DB, reloader, doc, opts)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	result.Warnings = append(result.Warnings, pluginResult.Warnings...)

	// Re-register imported sources with the scheduler so the new schedules are
	// live without restarting the server.
	if h.deps.Scheduler != nil && result.SourcesCreated+result.SourcesUpdated > 0 {
		for _, entry := range doc.Sources {
			if src, getErr := h.deps.DB.GetSource(entry.ID); getErr == nil && src != nil {
				h.deps.Scheduler.AddOrUpdateSource(*src)
			}
		}
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":           true,
		"ai_imported":       result.AIImported,
		"sources_created":   result.SourcesCreated,
		"sources_updated":   result.SourcesUpdated,
		"plugins_installed": pluginResult.Installed,
		"plugins_skipped":   pluginResult.Skipped,
		"warnings":          result.Warnings,
	})
}

// exportSources downloads a sources-only JSON document (no AI settings, no
// API keys unless they are part of a source config).
func (h *configHandlers) exportSources(c echo.Context) error {
	sources, err := h.deps.DB.GetSources()
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	if len(sources) == 0 {
		return detailErr(c, http.StatusBadRequest, "没有可导出的数据源")
	}
	doc := backup.BuildSources(sources, h.pluginsForSources(sources))
	raw, err := backup.Encode(doc)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}

	filename := fmt.Sprintf("grabby-sources-%s.json", time.Now().Format("20060102-150405"))
	c.Response().Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.Blob(http.StatusOK, "application/json; charset=utf-8", raw)
}

// importSources upserts only sources (plus any bundled plugin code). It never
// touches AI settings or already-collected content.
func (h *configHandlers) importSources(c echo.Context) error {
	body, err := readImportBody(c)
	if err != nil {
		return detailErr(c, http.StatusBadRequest, err.Error())
	}

	raw := body
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && len(envelope.Data) > 0 {
		raw = envelope.Data
	}

	doc, err := backup.Parse(raw)
	if err != nil {
		return detailErr(c, http.StatusBadRequest, err.Error())
	}

	pluginResult := h.applyImportedPlugins(doc.Plugins)
	result, err := backup.Apply(h.deps.DB, nil, doc, backup.Options{ImportSources: true})
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	result.Warnings = append(result.Warnings, pluginResult.Warnings...)

	if h.deps.Scheduler != nil && result.SourcesCreated+result.SourcesUpdated > 0 {
		for _, entry := range doc.Sources {
			if src, getErr := h.deps.DB.GetSource(entry.ID); getErr == nil && src != nil {
				h.deps.Scheduler.AddOrUpdateSource(*src)
			}
		}
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":           true,
		"sources_created":   result.SourcesCreated,
		"sources_updated":   result.SourcesUpdated,
		"plugins_installed": pluginResult.Installed,
		"plugins_skipped":   pluginResult.Skipped,
		"warnings":          result.Warnings,
	})
}
