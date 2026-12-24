package websocket

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"go-server/internal/config"
	"go-server/internal/domain/capture"
	"go-server/internal/infrastructure/browserregistry"
	"go-server/internal/infrastructure/browserws"
)

// Rejected extension reconnects can loop several times a second (for example
// a banned browser id), which used to write tens of thousands of warning lines
// per day to the desktop log. Warn once per key per interval; log the rest at
// debug so repeated attempts stay visible only when debugging.
var (
	rejectLogMu   sync.Mutex
	rejectLogSeen = map[string]time.Time{}
)

const rejectLogInterval = 5 * time.Minute

func logWSRejected(logger *zap.Logger, key, msg string, fields ...zap.Field) {
	now := time.Now()
	rejectLogMu.Lock()
	if len(rejectLogSeen) > 256 {
		for k, at := range rejectLogSeen {
			if now.Sub(at) > rejectLogInterval {
				delete(rejectLogSeen, k)
			}
		}
	}
	last, seen := rejectLogSeen[key]
	suppressed := seen && now.Sub(last) < rejectLogInterval
	if !suppressed {
		rejectLogSeen[key] = now
	}
	rejectLogMu.Unlock()
	if suppressed {
		logger.Debug(msg, fields...)
		return
	}
	logger.Warn(msg, fields...)
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// requireRemoteToken rejects a network-originated handshake when the desktop
// app is exposed beyond loopback and an API token is configured. The app's own
// WebView, the CLI and the Chrome extension all connect over loopback, so they
// are never challenged; the headless server is unaffected (DesktopMode is only
// set by the desktop shell).
func requireRemoteToken(w http.ResponseWriter, r *http.Request, logger *zap.Logger) bool {
	settings := config.GetSettings()
	if settings == nil || !settings.DesktopMode {
		return true
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
	}
	_, apiToken := settings.Credentials.Get()
	if apiToken == "" {
		return true
	}
	presented := r.URL.Query().Get("token")
	if presented == "" {
		presented = r.Header.Get("X-API-Key")
	}
	if presented == "" {
		presented = r.Header.Get("X-Grabby-Token")
	}
	if presented == "" {
		if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "bearer ") {
			presented = strings.TrimSpace(h[len("bearer "):])
		}
	}
	if subtle.ConstantTimeCompare([]byte(presented), []byte(apiToken)) == 1 {
		return true
	}
	logger.Warn("WebSocket rejected: missing or invalid API token for remote client",
		zap.String("path", r.URL.Path), zap.String("remote", r.RemoteAddr))
	http.Error(w, "Missing or invalid API token", http.StatusUnauthorized)
	return false
}

func HandleWebSocketBrowser(wm *browserws.WebSocketManager, registry *browserregistry.BrowserRegistry, logger *zap.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requireRemoteToken(w, r, logger) {
			return
		}
		connID := r.URL.Query().Get("conn_id")
		browserName := r.URL.Query().Get("name")
		if connID == "" || browserName == "" {
			logWSRejected(logger, "missing:"+connID+":"+browserName, "WebSocket rejected: missing browser id or name", zap.String("conn_id", connID), zap.String("name", browserName))
			http.Error(w, "Missing conn_id or name", http.StatusForbidden)
			return
		}
		if !registry.Validate(connID, browserName) {
			logWSRejected(logger, "unregistered:"+connID+":"+browserName, "WebSocket rejected: browser is not registered", zap.String("conn_id", connID), zap.String("name", browserName))
			http.Error(w, "Browser is not registered", http.StatusForbidden)
			return
		}
		if wm.HasConnection(connID) {
			logWSRejected(logger, "connected:"+connID, "WebSocket rejected: browser id already connected", zap.String("conn_id", connID))
			http.Error(w, "Browser id already connected", http.StatusConflict)
			return
		}
		if wm.IsBrowserNameActive(browserName) {
			logWSRejected(logger, "name-active:"+browserName, "WebSocket rejected: browser name already connected", zap.String("name", browserName))
			http.Error(w, "Browser name already connected", http.StatusConflict)
			return
		}

		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			logger.Error("WebSocket upgrade failed", zap.Error(err))
			return
		}

		conn := browserws.NewWSConn(ws, logger)
		wm.Connect(connID, conn)
		// A registration can be removed while this request upgrades. Once
		// the connection is visible to the registry's offline check, validate
		// again before exposing it to browser routing.
		if !registry.Validate(connID, browserName) {
			_ = conn.WriteJSON(capture.BrowserResponse{
				Type: "auth_response", Success: false, Error: "Browser is not registered",
			})
			_ = conn.Close()
			wm.Disconnect(connID)
			return
		}
		if err := wm.RegisterBrowserName(connID, browserName); err != nil {
			logger.Warn("WebSocket rejected after upgrade", zap.Error(err))
			_ = conn.WriteJSON(capture.BrowserResponse{
				Type:    "auth_response",
				Success: false,
				Error:   err.Error(),
			})
			_ = conn.Close()
			wm.Disconnect(connID)
			return
		}
		defer func() {
			wm.UnregisterBrowserName(connID)
			wm.Disconnect(connID)
		}()

		_ = conn.WriteJSON(capture.BrowserResponse{
			Type:      "auth_response",
			Success:   true,
			MessageID: "",
		})

		wm.ReadLoop(connID, conn)
	}
}

func HandleWebSocketCommand(wm *browserws.WebSocketManager, settings *config.Settings, logger *zap.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !requireRemoteToken(w, r, logger) {
			return
		}
		connID := r.URL.Query().Get("conn_id")
		if connID == "" {
			connID = uuid.New().String()
		}
		connID = "ws_command:" + connID

		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			logger.Error("WebSocket upgrade failed", zap.Error(err))
			return
		}

		conn := browserws.NewWSConn(ws, logger)
		wm.Connect(connID, conn)
		defer wm.Disconnect(connID)

		for {
			var cmd capture.BrowserRequest
			if err := conn.ReadJSON(&cmd); err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
					logger.Warn("Command WebSocket read error", zap.String("conn_id", connID), zap.Error(err))
				}
				return
			}

			if cmd.Command == "" || cmd.URL == "" {
				logger.Warn("Invalid command format", zap.String("command", cmd.Command), zap.String("url", cmd.URL))
				_ = conn.WriteJSON(capture.BrowserResponse{Error: "Invalid command format, requires 'command' and 'url'"})
				continue
			}

			if cmd.MessageID == "" {
				cmd.MessageID = uuid.New().String()
			}
			if cmd.Source == "" {
				cmd.Source = "ws_command"
			}
			if cmd.Action == "" {
				cmd.Action = cmd.Command
			}

			browserConnID, err := wm.ResolveBrowserConnID(cmd.Browser)
			if err != nil {
				logger.Error("Command target browser not available", zap.String("browser", cmd.Browser), zap.Error(err))
				_ = conn.WriteJSON(capture.BrowserResponse{Error: err.Error()})
				continue
			}
			logger.Info("Forwarding command to browser", zap.String("command", cmd.Command), zap.String("url", cmd.URL), zap.String("browser", cmd.Browser))

			ctx, cancel := context.WithTimeout(context.Background(), settings.WebsocketTimeoutDuration())
			resp, err := wm.SendMessage(ctx, &cmd, browserConnID)
			cancel()

			if err != nil {
				logger.Error("Command execution failed", zap.Error(err))
				_ = conn.WriteJSON(capture.BrowserResponse{Error: err.Error()})
				continue
			}

			logger.Info("Received response from browser, forwarding back")
			_ = conn.WriteJSON(resp)
		}
	}
}
