package ingestion

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Registry is a thread-safe factory registry of data-source Providers.
// Outer layers (Scraper, HTTP handlers, UI) interact only with Registry and
// Provider, keeping the external protocol stable as new sources are added.
type Registry struct {
	mu        sync.RWMutex
	order     []string
	factories map[string]ProviderFactory
	instances map[string]Provider
}

// NewRegistry creates an empty Provider registry.
func NewRegistry() *Registry {
	return &Registry{
		factories: make(map[string]ProviderFactory),
		instances: make(map[string]Provider),
	}
}

// Register registers a ProviderFactory under its ProviderDescriptor.Type.
// Re-registering an existing type replaces the factory while preserving order.
func (r *Registry) Register(factory ProviderFactory) error {
	if factory == nil {
		return fmt.Errorf("provider factory is nil")
	}
	inst := factory()
	if inst == nil {
		return fmt.Errorf("provider factory returned nil")
	}
	desc := inst.Descriptor()
	typeName := strings.ToLower(strings.TrimSpace(desc.Type))
	if typeName == "" {
		return fmt.Errorf("provider descriptor type is required")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.factories[typeName]; !exists {
		r.order = append(r.order, typeName)
	}
	r.factories[typeName] = factory
	r.instances[typeName] = inst
	return nil
}

// RegisterProvider registers a singleton Provider instance.
func (r *Registry) RegisterProvider(p Provider) error {
	if p == nil {
		return fmt.Errorf("provider is nil")
	}
	return r.Register(func() Provider { return p })
}

// Unregister removes a registered provider by source type (used when a dynamic
// plugin is disabled or removed).
func (r *Registry) Unregister(typeName string) {
	key := strings.ToLower(strings.TrimSpace(typeName))
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.factories, key)
	delete(r.instances, key)
	out := r.order[:0]
	for _, k := range r.order {
		if k != key {
			out = append(out, k)
		}
	}
	r.order = out
}

// Get returns a Provider for the given source type.
func (r *Registry) Get(typeName string) (Provider, bool) {
	key := strings.ToLower(strings.TrimSpace(typeName))
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.instances[key]
	return p, ok
}

// Create instantiates a fresh Provider using the registered factory.
func (r *Registry) Create(typeName string) (Provider, error) {
	key := strings.ToLower(strings.TrimSpace(typeName))
	r.mu.RLock()
	factory, ok := r.factories[key]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unsupported source type: %s", typeName)
	}
	return factory(), nil
}

// Has reports whether a source type is registered.
func (r *Registry) Has(typeName string) bool {
	_, ok := r.Get(typeName)
	return ok
}

// ListDescriptors returns all registered Provider descriptors in registration order.
func (r *Registry) ListDescriptors() []ProviderDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ProviderDescriptor, 0, len(r.order))
	for _, key := range r.order {
		if p, ok := r.instances[key]; ok {
			out = append(out, p.Descriptor())
		}
	}
	return out
}

// ValidateConfig validates a raw JSON config string against the registered
// provider for typeName.
func (r *Registry) ValidateConfig(typeName string, raw json.RawMessage) error {
	p, ok := r.Get(typeName)
	if !ok {
		return fmt.Errorf("unsupported source type: %s", typeName)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed != "" && trimmed != "{}" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return fmt.Errorf("invalid config JSON: %w", err)
		}
	}
	return p.ValidateConfig(raw)
}
