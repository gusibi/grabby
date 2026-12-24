package sqlite

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go-server/internal/domain/curation"
)

func newTemplateID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "tpl_" + hex.EncodeToString(b[:])
}

// WorkspaceTemplates returns custom templates for wsID (plus global custom
// templates with workspace_id=0), followed by the curated builtin templates.
func (d *Database) WorkspaceTemplates(wsID int64) ([]curation.PostTemplate, error) {
	rows, err := d.rdb.Query(
		`SELECT payload FROM workspace_templates WHERE workspace_id IN (?, 0) ORDER BY created_at DESC`,
		wsID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []curation.PostTemplate
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var t curation.PostTemplate
		if json.Unmarshal([]byte(raw), &t) != nil || strings.TrimSpace(t.ID) == "" {
			continue
		}
		t.Builtin = false
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out = append(out, curation.BuiltinTemplates()...)
	return out, nil
}

// GetWorkspaceTemplate looks up a template by ID (builtin first, then custom).
func (d *Database) GetWorkspaceTemplate(wsID int64, id string) (*curation.PostTemplate, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	for _, b := range curation.BuiltinTemplates() {
		if b.ID == id {
			cp := b
			return &cp, nil
		}
	}
	var raw string
	err := d.rdb.QueryRow(
		`SELECT payload FROM workspace_templates WHERE id = ? AND workspace_id IN (?, 0)`,
		id, wsID,
	).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var t curation.PostTemplate
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return nil, err
	}
	t.Builtin = false
	return &t, nil
}

// SaveWorkspaceTemplate inserts or updates a custom post template.
func (d *Database) SaveWorkspaceTemplate(t curation.PostTemplate) (curation.PostTemplate, error) {
	t.Name = strings.TrimSpace(t.Name)
	t.Platform = strings.TrimSpace(t.Platform)
	t.Format = strings.TrimSpace(t.Format)
	if t.Name == "" || t.Platform == "" {
		return t, fmt.Errorf("模板名称和平台不能为空")
	}
	if t.Format == "" {
		t.Format = "post"
	}
	if strings.HasPrefix(t.ID, "builtin:") {
		return t, fmt.Errorf("内置模板不可覆盖")
	}
	if strings.TrimSpace(t.ID) == "" {
		t.ID = newTemplateID()
	}
	t.Builtin = false
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	data, err := json.Marshal(t)
	if err != nil {
		return t, err
	}
	_, err = d.db.Exec(
		`INSERT INTO workspace_templates(id, workspace_id, name, platform, format, payload, created_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET name=excluded.name, platform=excluded.platform, format=excluded.format, payload=excluded.payload`,
		t.ID, t.WorkspaceID, t.Name, t.Platform, t.Format, string(data), t.CreatedAt.UTC().Format("2006-01-02 15:04:05"),
	)
	return t, err
}

// DeleteWorkspaceTemplate deletes a custom template owned by wsID (or global).
func (d *Database) DeleteWorkspaceTemplate(wsID int64, id string) error {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, "builtin:") {
		return fmt.Errorf("内置模板不可删除")
	}
	res, err := d.db.Exec(`DELETE FROM workspace_templates WHERE id = ? AND workspace_id IN (?, 0)`, id, wsID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("模板不存在")
	}
	return nil
}
