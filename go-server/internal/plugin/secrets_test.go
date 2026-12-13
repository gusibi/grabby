package plugin

import (
	"context"
	"testing"

	"go-server/internal/domain/source"
)

func TestPluginSharedSecretsFallbackAndOverride(t *testing.T) {
	store := &mockStore{settings: map[string]string{}}
	if err := savePluginSecrets(store, "monid", map[string]string{"api_key": "shared_secret_123456"}); err != nil {
		t.Fatal(err)
	}
	code := `
export const manifest = { type: "monid", name: "Monid", permissions: [] };
export function fetch(ctx) {
  return { items: [{ title: ctx.config.api_key || "missing", url: "https://example.com/1" }] };
}
`
	m, err := ParseManifest(code)
	if err != nil {
		t.Fatal(err)
	}
	deps := HostDeps{Store: store}

	// Empty per-source api_key inherits shared secret.
	res, _, err := ExecutePlugin(context.Background(), code, m, source.Source{ID: "s1", Config: `{"api_key":"","query":"AI"}`}, deps)
	if err != nil || len(res.Items) != 1 || res.Items[0].Title != "shared_secret_123456" {
		t.Fatalf("expected shared secret fallback, got res=%+v err=%v", res, err)
	}

	// Non-empty per-source api_key overrides shared secret.
	res, _, err = ExecutePlugin(context.Background(), code, m, source.Source{ID: "s2", Config: `{"api_key":"override_key"}`}, deps)
	if err != nil || len(res.Items) != 1 || res.Items[0].Title != "override_key" {
		t.Fatalf("expected per-source override, got res=%+v err=%v", res, err)
	}

	if got := MaskSecret("shared_secret_123456"); got != "shar••••3456" {
		t.Fatalf("unexpected mask: %q", got)
	}
}
