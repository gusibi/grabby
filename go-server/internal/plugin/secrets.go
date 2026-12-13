package plugin

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const pluginSecretsKeyPrefix = "js_plugin_secrets:"

// SecretStatus describes a stored plugin-level shared secret without leaking its value.
type SecretStatus struct {
	Set    bool   `json:"set"`
	Masked string `json:"masked,omitempty"`
}

func secretSettingKey(pluginType string) string {
	return pluginSecretsKeyPrefix + strings.ToLower(strings.TrimSpace(pluginType))
}

// IsSensitiveField returns true if a plugin config field key should be treated as a secret.
func IsSensitiveField(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return k == "api_key" || k == "apikey" || k == "token" || k == "password" ||
		strings.HasSuffix(k, "_key") || strings.HasSuffix(k, "_token") || strings.HasSuffix(k, "_secret")
}

// MaskSecret returns a short redacted preview of a secret value.
func MaskSecret(v string) string {
	r := []rune(strings.TrimSpace(v))
	if len(r) == 0 {
		return ""
	}
	if len(r) <= 4 {
		return "••••"
	}
	if len(r) <= 10 {
		return string(r[:2]) + "••••" + string(r[len(r)-2:])
	}
	return string(r[:4]) + "••••" + string(r[len(r)-4:])
}

func loadPluginSecrets(store StoreBackend, pluginType string) map[string]string {
	out := map[string]string{}
	if store == nil {
		return out
	}
	raw, err := store.GetSetting(secretSettingKey(pluginType), "")
	if err != nil || strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func savePluginSecrets(store StoreBackend, pluginType string, updates map[string]string) error {
	if store == nil {
		return fmt.Errorf("plugin store not available")
	}
	cur := loadPluginSecrets(store, pluginType)
	for k, v := range updates {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" {
			delete(cur, k)
		} else {
			cur[k] = v
		}
	}
	b, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	return store.SaveSetting(secretSettingKey(pluginType), string(b))
}

// GetSecretStatus returns masked metadata for all secret fields declared or stored for a plugin.
func (m *Manager) GetSecretStatus(pluginType string) (map[string]SecretStatus, error) {
	key := strings.ToLower(strings.TrimSpace(pluginType))
	m.mu.RLock()
	lp, ok := m.plugins[key]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("plugin not found: %s", pluginType)
	}
	stored := loadPluginSecrets(m.deps.Store, key)
	out := map[string]SecretStatus{}
	for _, f := range lp.info.Manifest.ConfigSchema {
		if IsSensitiveField(f.Key) {
			v := stored[f.Key]
			out[f.Key] = SecretStatus{Set: v != "", Masked: MaskSecret(v)}
		}
	}
	for k, v := range stored {
		if _, exists := out[k]; !exists {
			out[k] = SecretStatus{Set: v != "", Masked: MaskSecret(v)}
		}
	}
	return out, nil
}

// SaveSecrets updates shared plugin-level secrets (empty value clears a key).
func (m *Manager) SaveSecrets(pluginType string, updates map[string]string) (map[string]SecretStatus, error) {
	key := strings.ToLower(strings.TrimSpace(pluginType))
	m.mu.RLock()
	_, ok := m.plugins[key]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("plugin not found: %s", pluginType)
	}
	if err := savePluginSecrets(m.deps.Store, key, updates); err != nil {
		return nil, err
	}
	return m.GetSecretStatus(key)
}

func (m *Manager) secretSummary(pluginType string) map[string]SecretStatus {
	stored := loadPluginSecrets(m.deps.Store, pluginType)
	if len(stored) == 0 {
		return nil
	}
	keys := make([]string, 0, len(stored))
	for k := range stored {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]SecretStatus, len(keys))
	for _, k := range keys {
		out[k] = SecretStatus{Set: true, Masked: MaskSecret(stored[k])}
	}
	return out
}
