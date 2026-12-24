package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
)

// SnapshotTo writes a consistent copy of the whole database to path using
// SQLite's VACUUM INTO, which reads a single transaction. It runs on its own
// short-lived connection instead of the shared writer/reader pools, so exporting
// a large library does not stall live requests while it copies pages.
func (d *Database) SnapshotTo(path string) error {
	// VACUUM INTO takes a string literal, not a bound parameter, so quote the
	// path the way SQLite does. It comes from a temp directory we created.
	quoted := "'" + strings.ReplaceAll(path, "'", "''") + "'"
	if d.path == "" {
		// In-memory database: no second connection can see the schema.
		if _, err := d.db.Exec("VACUUM INTO " + quoted); err != nil {
			return fmt.Errorf("snapshot database: %w", err)
		}
		return nil
	}
	conn, err := sql.Open("sqlite", sqliteDSN(d.path, "busy_timeout(10000)"))
	if err != nil {
		return fmt.Errorf("open snapshot connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.Exec("VACUUM INTO " + quoted); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	return nil
}

// WipeContent deletes everything Grabby collected: items, analyses, reports,
// fetch logs and the platform/parse caches. Sources and the AI configuration
// stay, so the app keeps working and the user does not have to set it up
// again just to start over with content.
func (d *Database) WipeContent() error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	tables := []string{
		"ai_analyses",
		"fetch_log_items",
		"fetch_logs",
		"item_observations", "workspace_notes", "workspace_states", "workspace_runs",
		"scraped_items",
		"ai_daily_reports",
		"workspace_results",
		"ai_usage",
		"extract_cache",
		"capture_logs",
		"tweets",
		"reddit_posts",
		"xhs_notes",
	}
	for _, table := range tables {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			return fmt.Errorf("clear %s: %w", table, err)
		}
	}
	return tx.Commit()
}
