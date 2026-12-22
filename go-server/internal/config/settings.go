package config

import (
	"crypto/subtle"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/joho/godotenv"

	"go-server/internal/domain/ai"
)

// InternalTokenHeader carries the per-process desktop UI token on loopback
// requests, so the native window keeps working when the public API is off.
const InternalTokenHeader = "X-Grabby-Internal"

// Settings holds all server configuration.
// Values are read from environment variables (and .env file if present),
// falling back to sensible defaults.
type Settings struct {
	Host              string
	Port              int
	ConnectID         string
	AdminKey          string
	APIToken          string
	Debug             bool
	WebsocketTimeout  float64
	APIExtractTimeout float64
	DefaultBrowser    string // default browser name for routing; empty = first active connection
	AISettings        ai.AISettings

	// DesktopMode enables desktop-only auth behaviour: requests coming from the
	// local machine are always trusted, while remote callers need an API token.
	// The headless server never sets this, so its auth rules are unchanged.
	DesktopMode bool
	// Credentials is shared by every auth middleware instance so the desktop
	// settings page can change the token without restarting the server.
	Credentials *Credentials

	// Capability switches. Both default to on, including for zero-value
	// Settings (tests, embedded use); the router checks them per request so
	// the desktop settings page can toggle them live.
	capabilityMu sync.RWMutex
	serveAPISet  bool
	serveAPI     bool
	serveMCPSet  bool
	serveMCP     bool

	// internalToken authenticates the desktop app's own loopback UI against
	// the embedded HTTP server when the public API service is turned off.
	internalTokenMu sync.RWMutex
	internalToken   string
}

// ServeAPI reports whether the HTTP API service endpoints are exposed.
func (s *Settings) ServeAPI() bool {
	if s == nil {
		return true
	}
	s.capabilityMu.RLock()
	defer s.capabilityMu.RUnlock()
	if !s.serveAPISet {
		return true
	}
	return s.serveAPI
}

// SetServeAPI turns the HTTP API service endpoints on or off.
func (s *Settings) SetServeAPI(on bool) {
	if s == nil {
		return
	}
	s.capabilityMu.Lock()
	defer s.capabilityMu.Unlock()
	s.serveAPISet = true
	s.serveAPI = on
}

// ServeMCP reports whether the MCP endpoints are exposed.
func (s *Settings) ServeMCP() bool {
	if s == nil {
		return true
	}
	s.capabilityMu.RLock()
	defer s.capabilityMu.RUnlock()
	if !s.serveMCPSet {
		return true
	}
	return s.serveMCP
}

// SetServeMCP turns the MCP endpoints on or off.
func (s *Settings) SetServeMCP(on bool) {
	if s == nil {
		return
	}
	s.capabilityMu.Lock()
	defer s.capabilityMu.Unlock()
	s.serveMCPSet = true
	s.serveMCP = on
}

// WebsocketTimeoutDuration returns the current timeout for waiting on browser
// extension WebSocket responses, falling back to DefaultWebsocketTimeoutSeconds.
func (s *Settings) WebsocketTimeoutDuration() time.Duration {
	if s == nil {
		return time.Duration(DefaultWebsocketTimeoutSeconds) * time.Second
	}
	s.capabilityMu.RLock()
	secs := s.WebsocketTimeout
	s.capabilityMu.RUnlock()
	if secs <= 0 {
		return time.Duration(DefaultWebsocketTimeoutSeconds) * time.Second
	}
	return time.Duration(secs * float64(time.Second))
}

// SetWebsocketTimeoutSeconds updates the live browser WebSocket timeout (clamped
// to [MinWebsocketTimeoutSeconds, MaxWebsocketTimeoutSeconds]).
func (s *Settings) SetWebsocketTimeoutSeconds(seconds int) {
	if s == nil {
		return
	}
	clamped := ClampWebsocketTimeoutSeconds(seconds)
	s.capabilityMu.Lock()
	s.WebsocketTimeout = float64(clamped)
	s.capabilityMu.Unlock()
}

// SetInternalToken sets the per-process token the desktop UI uses. An empty
// token disables the bypass, so headless servers never accept one.
func (s *Settings) SetInternalToken(token string) {
	if s == nil {
		return
	}
	s.internalTokenMu.Lock()
	defer s.internalTokenMu.Unlock()
	s.internalToken = token
}

// InternalToken returns the desktop UI's loopback token.
func (s *Settings) InternalToken() string {
	if s == nil {
		return ""
	}
	s.internalTokenMu.RLock()
	defer s.internalTokenMu.RUnlock()
	return s.internalToken
}

// ValidInternalToken reports whether token matches the configured desktop UI
// token. A missing configured token never matches.
func (s *Settings) ValidInternalToken(token string) bool {
	want := s.InternalToken()
	if want == "" || token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(token)) == 1
}

// Credentials holds the mutable admin key / API token pair. All access is
// guarded so the settings endpoint can update it while requests are in flight.
type Credentials struct {
	mu       sync.RWMutex
	adminKey string
	apiToken string
}

func NewCredentials(adminKey, apiToken string) *Credentials {
	return &Credentials{adminKey: adminKey, apiToken: apiToken}
}

func (c *Credentials) Get() (string, string) {
	if c == nil {
		return "", ""
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.adminKey, c.apiToken
}

func (c *Credentials) Set(adminKey, apiToken string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.adminKey, c.apiToken = adminKey, apiToken
}

var (
	settings     *Settings
	settingsOnce sync.Once
)

// GetSettings returns the singleton Settings instance.
func GetSettings() *Settings {
	settingsOnce.Do(func() {
		settings = loadSettings()
	})
	return settings
}

func loadSettings() *Settings {
	// Load .env file if it exists; ignore errors when missing.
	_ = loadDotEnv()

	adminKey := GetEnv("GRABBY_ADMIN_KEY", "")
	apiToken := GetEnv("GRABBY_API_TOKEN", "")

	return &Settings{
		Host:              GetEnv("HOST", "0.0.0.0"),
		Port:              getEnvInt("PORT", 5040),
		ConnectID:         GetEnv("CONNECT_ID", "browser-tools"),
		AdminKey:          adminKey,
		APIToken:          apiToken,
		Debug:             getEnvBool("DEBUG", false),
		WebsocketTimeout:  getEnvFloat("WEBSOCKET_TIMEOUT", 60.0),
		APIExtractTimeout: getEnvFloat("API_EXTRACT_TIMEOUT", 60.0),
		DefaultBrowser:    GetEnv("DEFAULT_BROWSER", ""),
		serveAPISet:       true,
		serveAPI:          getEnvBool("GRABBY_SERVE_API", true),
		serveMCPSet:       true,
		serveMCP:          getEnvBool("GRABBY_SERVE_MCP", true),
		AISettings: ai.AISettings{
			Enabled:          getEnvBool("AI_ENABLED", false),
			Provider:         GetEnv("AI_PROVIDER", "gemini"),
			APIKey:           GetEnv("AI_API_KEY", ""),
			Model:            GetEnv("AI_MODEL", "googleai/gemini-2.0-flash"),
			BaseURL:          GetEnv("AI_BASE_URL", ""),
			QualityThreshold: getEnvInt("AI_QUALITY_THRESHOLD", 7),
		},
		Credentials: NewCredentials(adminKey, apiToken),
	}
}

// loadDotEnv tries to read .env from the working directory.
// Matches the Python version's behavior where .env is loaded before
// environment variables are read.
func loadDotEnv() error {
	return godotenv.Load(".env")
}

// GetEnv returns the environment variable value or a default.
// Exported so that bootstrap can read DB_PATH and other keys.
func GetEnv(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	v := os.Getenv(key)
	if v == "" {
		return defaultVal
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return defaultVal
	}
	return i
}

// GetEnvBool reads a boolean environment variable with a default.
func GetEnvBool(key string, defaultVal bool) bool {
	return getEnvBool(key, defaultVal)
}

func getEnvBool(key string, defaultVal bool) bool {
	v := strings.ToLower(os.Getenv(key))
	if v == "" {
		return defaultVal
	}
	return v == "true" || v == "1" || v == "yes"
}

func getEnvFloat(key string, defaultVal float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return defaultVal
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return defaultVal
	}
	return f
}
