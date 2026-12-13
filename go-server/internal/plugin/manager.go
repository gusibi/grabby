package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

const disabledPluginsSettingKey = "js_plugins_disabled"

// ProviderRegistrar is the minimal interface PluginManager needs to sync
// enabled JS plugins into the Scraper's ingestion Registry.
type ProviderRegistrar interface {
	RegisterProvider(p ingestion.Provider) error
	UnregisterProvider(typeName string)
}

type loadedPlugin struct {
	info PluginInfo
	code string
}

// jsProvider wraps one loaded JS plugin as a standard ingestion.Provider.
type jsProvider struct {
	manifest Manifest
	code     string
	deps     HostDeps
}

func (p *jsProvider) Descriptor() ingestion.ProviderDescriptor {
	return p.manifest.Descriptor()
}

func (p *jsProvider) ValidateConfig(_ json.RawMessage) error {
	return nil
}

func (p *jsProvider) Fetch(ctx context.Context, req ingestion.FetchRequest) (*ingestion.FetchResult, error) {
	res, _, err := ExecutePlugin(ctx, p.code, p.manifest, req.Source, p.deps)
	return res, err
}

// Manager discovers, validates, persists, hot-reloads, and dry-runs .js
// plugins from pluginsDir, keeping the ingestion Registry synchronized.
type Manager struct {
	mu         sync.RWMutex
	pluginsDir string
	deps       HostDeps
	registrar  ProviderRegistrar
	plugins    map[string]*loadedPlugin // keyed by manifest.Type (or filename if load failed)
	registered map[string]struct{}      // currently registered types in registrar
}

// NewManager creates a PluginManager backed by pluginsDir.
func NewManager(pluginsDir string, deps HostDeps, registrar ProviderRegistrar) *Manager {
	if pluginsDir != "" {
		if abs, err := filepath.Abs(pluginsDir); err == nil {
			pluginsDir = abs
		}
	}
	if deps.AudioDir == "" && pluginsDir != "" {
		deps.AudioDir = filepath.Join(pluginsDir, ".audio")
	}
	return &Manager{
		pluginsDir: pluginsDir,
		deps:       deps,
		registrar:  registrar,
		plugins:    make(map[string]*loadedPlugin),
		registered: make(map[string]struct{}),
	}
}

// PluginsDir returns the directory where .js plugin files live.
func (m *Manager) PluginsDir() string {
	return m.pluginsDir
}

// AudioDir returns the managed directory for plugin TTS audio assets.
func (m *Manager) AudioDir() string {
	return m.deps.AudioDir
}

// Reload scans pluginsDir for *.js files, parses manifests, and synchronizes
// enabled plugins into the ingestion Registry.
func (m *Manager) Reload() ([]PluginInfo, error) {
	if m.pluginsDir == "" {
		return nil, nil
	}
	if err := os.MkdirAll(m.pluginsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create plugins dir: %w", err)
	}

	disabledSet := m.loadDisabledSet()
	entries, err := os.ReadDir(m.pluginsDir)
	if err != nil {
		return nil, fmt.Errorf("read plugins dir: %w", err)
	}

	next := make(map[string]*loadedPlugin)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".js") {
			continue
		}
		fullPath := filepath.Join(m.pluginsDir, entry.Name())
		rawBytes, readErr := os.ReadFile(fullPath)
		fi, _ := entry.Info()
		modTime := time.Now()
		if fi != nil {
			modTime = fi.ModTime()
		}
		if readErr != nil {
			key := entry.Name()
			next[key] = &loadedPlugin{
				info: PluginInfo{
					Type:      key,
					FileName:  entry.Name(),
					LoadError: readErr.Error(),
					UpdatedAt: modTime,
				},
			}
			continue
		}

		code := string(rawBytes)
		manifest, parseErr := ParseManifest(code)
		if parseErr != nil {
			key := entry.Name()
			next[key] = &loadedPlugin{
				info: PluginInfo{
					Type:      key,
					FileName:  entry.Name(),
					LoadError: parseErr.Error(),
					UpdatedAt: modTime,
				},
				code: code,
			}
			continue
		}

		_, isDisabled := disabledSet[manifest.Type]
		next[manifest.Type] = &loadedPlugin{
			info: PluginInfo{
				Type:      manifest.Type,
				FileName:  entry.Name(),
				Enabled:   !isDisabled,
				Manifest:  manifest,
				UpdatedAt: modTime,
			},
			code: code,
		}
	}

	m.mu.Lock()
	// Unregister previously registered plugins that are removed or disabled.
	if m.registrar != nil {
		for prevType := range m.registered {
			lp, ok := next[prevType]
			if !ok || !lp.info.Enabled || lp.info.LoadError != "" {
				m.registrar.UnregisterProvider(prevType)
				delete(m.registered, prevType)
			}
		}
		for typ, lp := range next {
			if lp.info.Enabled && lp.info.LoadError == "" {
				prov := &jsProvider{
					manifest: lp.info.Manifest,
					code:     lp.code,
					deps:     m.deps,
				}
				if err := m.registrar.RegisterProvider(prov); err != nil {
					lp.info.LoadError = err.Error()
					lp.info.Enabled = false
				} else {
					m.registered[typ] = struct{}{}
				}
			}
		}
	}
	m.plugins = next
	list := m.listLocked()
	m.mu.Unlock()

	if m.deps.Logger != nil {
		m.deps.Logger.Info("JS plugins reloaded", zap.Int("count", len(list)), zap.String("dir", m.pluginsDir))
	}
	return list, nil
}

// List returns all discovered plugins sorted by name/type.
func (m *Manager) List() []PluginInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.listLocked()
}

func (m *Manager) listLocked() []PluginInfo {
	out := make([]PluginInfo, 0, len(m.plugins))
	for _, lp := range m.plugins {
		info := lp.info
		info.Secrets = m.secretSummary(info.Type)
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Type < out[j].Type
	})
	return out
}

// GetCode returns the JS source code of an installed plugin.
func (m *Manager) GetCode(pluginType string) (string, *PluginInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	lp, ok := m.plugins[strings.ToLower(strings.TrimSpace(pluginType))]
	if !ok {
		lp, ok = m.plugins[pluginType]
	}
	if !ok {
		return "", nil, fmt.Errorf("plugin not found: %s", pluginType)
	}
	info := lp.info
	return lp.code, &info, nil
}

// Install validates JS plugin source code, writes it to pluginsDir, and
// reloads the registry so it becomes immediately usable.
func (m *Manager) Install(fileName, code string, enable bool) (*PluginInfo, error) {
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("plugin code is empty")
	}
	manifest, err := ParseManifest(code)
	if err != nil {
		return nil, err
	}

	safeFile := sanitizePluginFileName(fileName, manifest.Type)
	if err := os.MkdirAll(m.pluginsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create plugins dir: %w", err)
	}
	fullPath := filepath.Join(m.pluginsDir, safeFile)
	if err := os.WriteFile(fullPath, []byte(code), 0o644); err != nil {
		return nil, fmt.Errorf("write plugin file: %w", err)
	}

	disabledSet := m.loadDisabledSet()
	if enable {
		delete(disabledSet, manifest.Type)
	} else {
		disabledSet[manifest.Type] = struct{}{}
	}
	_ = m.saveDisabledSet(disabledSet)

	if _, err := m.Reload(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if lp, ok := m.plugins[manifest.Type]; ok {
		info := lp.info
		return &info, nil
	}
	return nil, fmt.Errorf("plugin installed but not found after reload")
}

// SetEnabled enables or disables an installed plugin and updates Registry immediately.
func (m *Manager) SetEnabled(pluginType string, enabled bool) (*PluginInfo, error) {
	key := strings.ToLower(strings.TrimSpace(pluginType))
	m.mu.RLock()
	_, ok := m.plugins[key]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("plugin not found: %s", pluginType)
	}

	disabledSet := m.loadDisabledSet()
	if enabled {
		delete(disabledSet, key)
	} else {
		disabledSet[key] = struct{}{}
	}
	if err := m.saveDisabledSet(disabledSet); err != nil {
		return nil, err
	}
	if _, err := m.Reload(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if lp, ok := m.plugins[key]; ok {
		info := lp.info
		return &info, nil
	}
	return nil, fmt.Errorf("plugin not found after reload: %s", pluginType)
}

// Delete removes the plugin .js file from disk and unregisters it from Registry.
func (m *Manager) Delete(pluginType string) error {
	m.mu.RLock()
	lp, ok := m.plugins[strings.ToLower(strings.TrimSpace(pluginType))]
	if !ok {
		lp, ok = m.plugins[pluginType]
	}
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("plugin not found: %s", pluginType)
	}

	fullPath := filepath.Join(m.pluginsDir, lp.info.FileName)
	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove plugin file: %w", err)
	}
	disabledSet := m.loadDisabledSet()
	delete(disabledSet, lp.info.Type)
	_ = m.saveDisabledSet(disabledSet)

	_, err := m.Reload()
	return err
}

// DryRun executes a plugin's fetch(ctx) without writing items to the database so
// users can verify output and logs before adding a scheduled source.
func (m *Manager) DryRun(ctx context.Context, pluginType, configJSON, sampleURL string) *DryRunResult {
	start := time.Now()
	m.mu.RLock()
	lp, ok := m.plugins[strings.ToLower(strings.TrimSpace(pluginType))]
	m.mu.RUnlock()
	if !ok {
		return &DryRunResult{Error: fmt.Sprintf("plugin not found: %s", pluginType)}
	}
	if lp.info.LoadError != "" {
		return &DryRunResult{Error: lp.info.LoadError}
	}
	if strings.TrimSpace(configJSON) == "" || strings.TrimSpace(configJSON) == "{}" {
		defaults := map[string]any{}
		for _, field := range lp.info.Manifest.ConfigSchema {
			if field.Default != nil {
				defaults[field.Key] = field.Default
			}
		}
		if b, err := json.Marshal(defaults); err == nil {
			configJSON = string(b)
		} else {
			configJSON = "{}"
		}
	}
	src := source.Source{
		ID:              "dryrun-" + lp.info.Type,
		Name:            lp.info.Manifest.Name,
		Type:            lp.info.Type,
		URL:             sampleURL,
		Config:          configJSON,
		DefaultCategory: lp.info.Manifest.DefaultCategory,
	}

	res, logs, err := ExecutePlugin(ctx, lp.code, lp.info.Manifest, src, m.deps)
	out := &DryRunResult{
		Logs:       logs,
		DurationMs: time.Since(start).Milliseconds(),
	}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if res != nil {
		out.Items = res.Items
		out.Health = res.Health
	}
	return out
}

func (m *Manager) loadDisabledSet() map[string]struct{} {
	set := map[string]struct{}{}
	if m.deps.Store == nil {
		return set
	}
	raw, err := m.deps.Store.GetSetting(disabledPluginsSettingKey, "")
	if err != nil || strings.TrimSpace(raw) == "" {
		return set
	}
	var list []string
	if json.Unmarshal([]byte(raw), &list) == nil {
		for _, t := range list {
			if k := strings.ToLower(strings.TrimSpace(t)); k != "" {
				set[k] = struct{}{}
			}
		}
	}
	return set
}

func (m *Manager) saveDisabledSet(set map[string]struct{}) error {
	if m.deps.Store == nil {
		return nil
	}
	list := make([]string, 0, len(set))
	for k := range set {
		list = append(list, k)
	}
	sort.Strings(list)
	b, _ := json.Marshal(list)
	return m.deps.Store.SaveSetting(disabledPluginsSettingKey, string(b))
}

func sanitizePluginFileName(fileName, fallbackType string) string {
	base := filepath.Base(strings.TrimSpace(fileName))
	if base == "" || base == "." || base == "/" {
		base = fallbackType + ".js"
	}
	if !strings.HasSuffix(strings.ToLower(base), ".js") {
		base += ".js"
	}
	return base
}

// SamplePluginTemplate returns a ready-to-use example JS plugin so users can
// test or start authoring their own plugin in one click.
const SamplePluginTemplate = `export const manifest = {
  type: "v2ex_hot",
  name: "V2EX 热门主题",
  version: "1.0.0",
  author: "Grabby",
  description: "通过公开 API 抓取 V2EX 当前热门主题，支持按最少回复数过滤。",
  requires_browser: false,
  default_category: "discussion",
  url_required: false,
  permissions: ["domain:www.v2ex.com"],
  config_schema: [
    { key: "min_replies", label: "最少回复数", type: "int", default: 10, placeholder: "10" }
  ]
};

export function fetch(ctx) {
  const minReplies = Number(ctx.config.min_replies || 0);
  const res = grabby.http.get("https://www.v2ex.com/api/topics/hot.json");
  if (!res.ok) {
    throw new Error("V2EX HTTP " + res.status);
  }
  const topics = JSON.parse(res.body);
  grabby.log.info("Fetched " + topics.length + " hot topics from V2EX");

  const items = [];
  for (const t of topics) {
    if ((t.replies || 0) < minReplies) continue;
    if (grabby.store.hasItem(t.url)) continue;
    items.push({
      title: t.title,
      url: t.url,
      origin_source: "V2EX · " + (t.node && t.node.title ? t.node.title : "热门"),
      summary: (t.content || "").slice(0, 220),
      content: t.content || t.title,
      published_at: t.created,
      metadata: {
        replies: t.replies,
        node: t.node ? t.node.name : "",
        author: t.member ? t.member.username : ""
      }
    });
  }
  return { items };
}
`
