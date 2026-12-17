package sqlite

import (
	"path/filepath"
	"testing"

	"go-server/internal/domain/curation"
)

func TestWorkspaceTemplatesCRUD(t *testing.T) {
	db, err := NewDatabase(filepath.Join(t.TempDir(), "tpl.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	saved, err := db.SaveWorkspaceTemplate(curation.PostTemplate{
		WorkspaceID: 1,
		Name:        "自定义避坑模板",
		Platform:    "小红书",
		Format:      "post",
		HookPattern: "痛点+数字",
		Structure:   []string{"P1 封面", "P2 痛点", "P3 清单"},
	})
	if err != nil || saved.ID == "" {
		t.Fatalf("save failed: %v %+v", err, saved)
	}
	list, err := db.WorkspaceTemplates(1)
	if err != nil || len(list) <= len(curation.BuiltinTemplates()) {
		t.Fatalf("expected custom + builtin templates, got %d err=%v", len(list), err)
	}
	if list[0].ID != saved.ID || list[0].Builtin {
		t.Fatalf("expected custom template first, got %+v", list[0])
	}
	got, err := db.GetWorkspaceTemplate(1, saved.ID)
	if err != nil || got == nil || got.Name != "自定义避坑模板" {
		t.Fatalf("get failed: %v %+v", err, got)
	}
	if err := db.DeleteWorkspaceTemplate(1, "builtin:x-contrarian"); err == nil {
		t.Fatal("should refuse deleting builtin template")
	}
	if err := db.DeleteWorkspaceTemplate(1, saved.ID); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
}
