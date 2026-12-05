package ingestion

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
)

type stubProvider struct {
	desc        ProviderDescriptor
	validateErr error
	items       []item.ScrapedItem
}

func (s *stubProvider) Descriptor() ProviderDescriptor { return s.desc }

func (s *stubProvider) ValidateConfig(raw json.RawMessage) error { return s.validateErr }

func (s *stubProvider) Fetch(_ context.Context, _ FetchRequest) (*FetchResult, error) {
	return &FetchResult{Items: s.items}, nil
}

func TestRegistryRegisterAndLookup(t *testing.T) {
	reg := NewRegistry()

	p1 := &stubProvider{
		desc: ProviderDescriptor{
			Type:        "custom_a",
			Name:        "Custom A",
			URLRequired: true,
			ConfigSchema: []FieldSpec{
				{Key: "limit", Label: "Limit", Type: FieldInt, Default: 20},
			},
		},
		items: []item.ScrapedItem{{Title: "Hello", URL: "https://example.com/1"}},
	}
	p2 := &stubProvider{
		desc: ProviderDescriptor{
			Type:            "custom_b",
			Name:            "Custom B",
			RequiresBrowser: true,
		},
		validateErr: fmt.Errorf("bad config"),
	}

	if err := reg.RegisterProvider(p1); err != nil {
		t.Fatalf("register p1: %v", err)
	}
	if err := reg.RegisterProvider(p2); err != nil {
		t.Fatalf("register p2: %v", err)
	}

	descs := reg.ListDescriptors()
	if len(descs) != 2 || descs[0].Type != "custom_a" || descs[1].Type != "custom_b" {
		t.Fatalf("unexpected descriptors: %+v", descs)
	}

	got, ok := reg.Get("CUSTOM_A")
	if !ok {
		t.Fatalf("expected case-insensitive lookup to succeed")
	}
	res, err := got.Fetch(context.Background(), FetchRequest{Source: source.Source{ID: "s1", Type: "custom_a"}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("unexpected fetch result: %+v, err=%v", res, err)
	}

	if err := reg.ValidateConfig("custom_a", json.RawMessage(`{"limit":10}`)); err != nil {
		t.Fatalf("expected valid config: %v", err)
	}
	if err := reg.ValidateConfig("custom_b", json.RawMessage(`{}`)); err == nil {
		t.Fatalf("expected validate error from p2")
	}
	if err := reg.ValidateConfig("missing", json.RawMessage(`{}`)); err == nil {
		t.Fatalf("expected error for unknown provider")
	}
}
