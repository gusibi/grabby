package nativeui

import (
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo/ui"
	"go-server/internal/plugin"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestSourcePluginLayout(t *testing.T) {
	raw, err := os.ReadFile("../../plugins/monid.js")
	if err != nil {
		t.Fatal(err)
	}
	m, err := plugin.ParseManifest(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(m.Descriptor())
	var desc ProviderDescriptor
	if err = json.Unmarshal(data, &desc); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{1180, 950}, {580, 690}, {1920, 1050}} {
		a := fixtureApp()
		a.view = "sources"
		a.providers = []ProviderDescriptor{desc}
		a.openSourceDialog(nil)
		a.sourceEditing.Type = "monid"
		a.sourceEditing.Name = "Reddit AI 工具"
		a.sourceEditing.Category = "AI"
		a.loadSourceConfigDraft(`{"api_key":"example-only","mode":"reddit","query":"AI tools"}`)
		tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
		tt.Frame()
		if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("monid-%d.png", size[0])))
			if err != nil {
				t.Fatal(err)
			}
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		panel, ok := tt.AccessByRole(ui.RoleDialog, "")
		if !ok {
			t.Fatal("dialog missing")
		}
		for _, label := range []string{tr("Name"), "Monid API Key", tr("Topic group")} {
			field, ok := tt.AccessByRole(ui.RoleTextField, label)
			if !ok || field.Bounds.X+field.Bounds.W > panel.Bounds.X+panel.Bounds.W-16 {
				t.Errorf("field %s outside panel", label)
			}
			if label == "Monid API Key" && field.Value == "example-only" {
				t.Error("key visible")
			}
		}
		for _, label := range []string{tr("Cancel"), tr("Save")} {
			b, ok := tt.Find(label)
			if !ok || b.X+b.W > panel.Bounds.X+panel.Bounds.W-16 || b.Y+b.H > panel.Bounds.Y+panel.Bounds.H {
				t.Errorf("%s %v outside %v", label, b, panel.Bounds)
			}
		}
	}
}
