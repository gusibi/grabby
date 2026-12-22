package httpiface

import (
	"embed"
	"net/http"
	"strings"

	aiapp "go-server/internal/application/ai"
	"go-server/internal/application/podcast"
	"go-server/internal/application/scheduler"
	"go-server/internal/application/scraping"
	"go-server/internal/config"
	"go-server/internal/infrastructure/browserregistry"
	"go-server/internal/infrastructure/browserws"
	"go-server/internal/infrastructure/catalog"
	"go-server/internal/infrastructure/media"
	"go-server/internal/infrastructure/sqlite"
	mcpiface "go-server/internal/interfaces/mcp"
	wsiface "go-server/internal/interfaces/websocket"
	"go-server/internal/plugin"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"go.uber.org/zap"
)

// Dependencies holds all dependencies needed by HTTP handlers.
type Dependencies struct {
	Settings        *config.Settings
	Logger          *zap.Logger
	DB              *sqlite.Database
	WSManager       *browserws.WebSocketManager
	BrowserRegistry *browserregistry.BrowserRegistry
	AIEngine        *aiapp.AIEngine
	DailyManager    *aiapp.AIDailyManager
	PodcastManager  *podcast.Manager
	Catalog         *catalog.Service
	TaskQueue       *scraping.TaskQueue
	Scraper         *scraping.Scraper
	PluginManager   *plugin.Manager
	Scheduler       *scheduler.Scheduler
	StaticFS        embed.FS
	MediaDir        string
}

// NewRouter creates and returns a fully-configured Echo router.
func NewRouter(deps Dependencies) *echo.Echo {
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.Use(middleware.Recover())
	e.Use(capabilityGate(deps.Settings))

	auth := newAdminAuth(deps.Settings)
	openAPI := e.Group("/open/api")
	api := e.Group("/api")
	api.Use(auth.middleware)

	RegisterAuthHandlers(api, deps)
	RegisterHandlers(openAPI, api, deps)
	RegisterCurationHandlers(openAPI, api, deps)
	RegisterPluginHandlers(openAPI, api, deps)
	RegisterFeedHandlers(openAPI, api, deps)
	RegisterBrowserHandlers(api, deps)
	RegisterTwitterHandlers(api, deps)
	RegisterRedditHandlers(api, deps)
	RegisterXiaohongshuHandlers(api, deps)
	RegisterGSCHandlers(api, deps)
	RegisterAIHandlers(openAPI, api, deps)
	RegisterConfigHandlers(api, deps)
	RegisterDataHandlers(api, deps)
	e.GET("/ws_browser", wrapHandlerFunc(wsiface.HandleWebSocketBrowser(deps.WSManager, deps.BrowserRegistry, deps.Logger)))
	e.GET("/ws_command", wrapHandlerFunc(wsiface.HandleWebSocketCommand(deps.WSManager, deps.Settings, deps.Logger)))

	// MCP endpoints, token-protected so an agent can connect directly:
	//   POST/GET /mcp        -> streamable HTTP transport (current standard)
	//   GET      /mcp/sse    -> legacy SSE transport
	//   POST     /mcp/message-> legacy SSE message channel
	mcpSvrs := mcpiface.NewServer(mcpiface.Deps{
		WM:       deps.WSManager,
		DB:       deps.DB,
		Scraper:  deps.Scraper,
		AIEngine: deps.AIEngine,
		Settings: deps.Settings,
		Logger:   deps.Logger,
	})
	mcpGroup := e.Group("/mcp", auth.tokenMiddleware)
	mcpGroup.Any("", echo.WrapHandler(mcpSvrs.Streamable))
	mcpGroup.Any("/", echo.WrapHandler(mcpSvrs.Streamable))
	mcpGroup.Any("/sse", echo.WrapHandler(mcpSvrs.SSE))
	mcpGroup.Any("/message", echo.WrapHandler(mcpSvrs.SSE))

	RegisterStaticHandlers(e, deps.StaticFS, deps.Logger)
	return e
}

// capabilityGate enforces the independent HTTP API and MCP switches. The MCP
// routes live under /mcp; everything else is part of the API service, except
// the small browser-extension handshake (/ws_browser and its registration
// call), which is core infrastructure both modes rely on.
//
// When the API service is disabled, the desktop app's native window still
// reaches its embedded server through the per-process internal token it sends
// on loopback requests. Headless servers never configure such a token.
func capabilityGate(settings *config.Settings) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			path := c.Request().URL.Path
			isMCP := path == "/mcp" || strings.HasPrefix(path, "/mcp/")
			if isMCP {
				if settings == nil || settings.ServeMCP() {
					return next(c)
				}
				return c.JSON(http.StatusNotFound, map[string]any{
					"success": false,
					"error":   "MCP server is disabled",
				})
			}
			// The reader WebView fetches mirrored images as plain <img>
			// requests and cannot attach the desktop internal token. Loopback
			// callers in desktop mode are already trusted by the auth layer.
			if strings.HasPrefix(path, media.MediaRoutePrefix) && newAdminAuth(settings).desktopLocal(c.Request()) {
				return next(c)
			}
			// The card studio WebView navigates to its document before any
			// preload script can attach the internal token; its later fetch
			// calls carry the token themselves. Trust the initial GET from the
			// local desktop viewer just like media above.
			if c.Request().Method == http.MethodGet && workspaceCardsPagePath(path) && newAdminAuth(settings).desktopLocal(c.Request()) {
				return next(c)
			}
			if settings == nil || settings.ServeAPI() {
				return next(c)
			}
			if path == "/ws_browser" || path == "/api/browsers/register" {
				return next(c)
			}
			if settings.ValidInternalToken(c.Request().Header.Get(config.InternalTokenHeader)) {
				return next(c)
			}
			return c.JSON(http.StatusNotFound, map[string]any{
				"success": false,
				"error":   "HTTP API service is disabled",
			})
		}
	}
}

// workspaceCardsPagePath matches the card studio GET document route:
// /api/workspaces/<id>/drafts/<draftId>/cards.
func workspaceCardsPagePath(path string) bool {
	const prefix = "/api/workspaces/"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, "/cards") {
		return false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(path, prefix), "/cards")
	parts := strings.Split(rest, "/")
	return len(parts) == 3 && parts[0] != "" && parts[1] == "drafts" && parts[2] != ""
}
