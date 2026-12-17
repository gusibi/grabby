package sqlite

import (
	"fmt"
	"strings"
)

// SnapshotTo writes a consistent copy of the whole database to path using
// SQLite's VACUUM INTO, which reads a single transaction and needs no write
// lock on the live connection.
func (d *Database) SnapshotTo(path string) error {
	// VACUUM INTO takes a string literal, not a bound parameter, so quote the
	// path the way SQLite does. It comes from a temp directory we created.
	quoted := "'" + strings.ReplaceAll(path, "'", "''") + "'"
	if _, err := d.db.Exec("VACUUM INTO " + quoted); err != nil {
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
