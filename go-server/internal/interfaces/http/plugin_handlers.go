package httpiface

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v4"

	"go-server/internal/plugin"
)

type pluginHandlers struct {
	deps Dependencies
}

// RegisterPluginHandlers exposes JS data-source plugin management endpoints.
func RegisterPluginHandlers(openAPI, api *echo.Group, deps Dependencies) {
	h := &pluginHandlers{deps: deps}

	api.GET("/plugins", h.listPlugins)
	api.POST("/plugins", h.installPlugin)
	api.POST("/plugins/reload", h.reloadPlugins)
	api.GET("/plugins/:type/code", h.getPluginCode)
	api.GET("/plugins/:type/secrets", h.getPluginSecrets)
	api.POST("/plugins/:type/secrets", h.savePluginSecrets)
	api.POST("/plugins/:type/toggle", h.togglePlugin)
	api.DELETE("/plugins/:type", h.deletePlugin)
	api.POST("/plugins/:type/dry-run", h.dryRunPlugin)
	openAPI.GET("/plugins/audio/:file", h.servePluginAudio)
}

func (h *pluginHandlers) listPlugins(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return c.JSON(http.StatusOK, map[string]any{
			"plugins":         []plugin.PluginInfo{},
			"plugins_dir":     "",
			"sample_template": plugin.SamplePluginTemplate,
		})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"plugins":         h.deps.PluginManager.List(),
		"plugins_dir":     h.deps.PluginManager.PluginsDir(),
		"sample_template": plugin.SamplePluginTemplate,
	})
}

func (h *pluginHandlers) reloadPlugins(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	list, err := h.deps.PluginManager.Reload()
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"plugins":     list,
		"plugins_dir": h.deps.PluginManager.PluginsDir(),
	})
}

func (h *pluginHandlers) installPlugin(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	var body struct {
		FileName string `json:"file_name"`
		Code     string `json:"code"`
		Enabled  *bool  `json:"enabled"`
	}
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	enable := true
	if body.Enabled != nil {
		enable = *body.Enabled
	}
	info, err := h.deps.PluginManager.Install(body.FileName, body.Code, enable)
	if err != nil {
		return detailErr(c, http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, info)
}

func (h *pluginHandlers) getPluginCode(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	code, info, err := h.deps.PluginManager.GetCode(c.Param("type"))
	if err != nil {
		return detailErr(c, http.StatusNotFound, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"plugin": info,
		"code":   code,
	})
}

func (h *pluginHandlers) getPluginSecrets(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	status, err := h.deps.PluginManager.GetSecretStatus(c.Param("type"))
	if err != nil {
		return detailErr(c, http.StatusNotFound, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"type":    c.Param("type"),
		"secrets": status,
	})
}

func (h *pluginHandlers) savePluginSecrets(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	var body struct {
		Secrets map[string]string `json:"secrets"`
	}
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	status, err := h.deps.PluginManager.SaveSecrets(c.Param("type"), body.Secrets)
	if err != nil {
		return detailErr(c, http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{
		"type":    c.Param("type"),
		"secrets": status,
	})
}

func (h *pluginHandlers) togglePlugin(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	info, err := h.deps.PluginManager.SetEnabled(c.Param("type"), body.Enabled)
	if err != nil {
		return detailErr(c, http.StatusNotFound, err.Error())
	}
	return c.JSON(http.StatusOK, info)
}

func (h *pluginHandlers) deletePlugin(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	if err := h.deps.PluginManager.Delete(c.Param("type")); err != nil {
		return detailErr(c, http.StatusNotFound, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *pluginHandlers) dryRunPlugin(c echo.Context) error {
	if h.deps.PluginManager == nil {
		return detailErr(c, http.StatusServiceUnavailable, "Plugin manager not available")
	}
	var body struct {
		Config string `json:"config"`
		URL    string `json:"url"`
	}
	_ = c.Bind(&body)
	res := h.deps.PluginManager.DryRun(c.Request().Context(), c.Param("type"), body.Config, body.URL)
	return c.JSON(http.StatusOK, res)
}

func (h *pluginHandlers) servePluginAudio(c echo.Context) error {
	if h.deps.PluginManager == nil || h.deps.PluginManager.AudioDir() == "" {
		return detailErr(c, http.StatusNotFound, "Audio not available")
	}
	name := filepath.Base(strings.TrimSpace(c.Param("file")))
	if name == "" || name == "." || !strings.HasSuffix(strings.ToLower(name), ".mp3") {
		return detailErr(c, http.StatusBadRequest, "Invalid audio file")
	}
	return c.File(filepath.Join(h.deps.PluginManager.AudioDir(), name))
}
