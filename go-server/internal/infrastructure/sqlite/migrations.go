package sqlite

import (
	"database/sql"
	"fmt"
)

func (d *Database) migrate() error {
	var version int
	err := d.rdb.QueryRow("PRAGMA user_version").Scan(&version)
	if err != nil {
		return fmt.Errorf("failed to query user_version: %w", err)
	}

	if version < 1 {
		createSourcesSQL := `
		CREATE TABLE IF NOT EXISTS sources (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			url TEXT NOT NULL,
			schedule TEXT NOT NULL,
			enabled INTEGER DEFAULT 1,
			default_category TEXT DEFAULT 'auto',
			config TEXT DEFAULT '{}',
			last_etag TEXT,
			last_modified TEXT,
			last_fetch_at DATETIME,
			last_fetch_status TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`

		createItemsSQL := `
		CREATE TABLE IF NOT EXISTS scraped_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_id TEXT NOT NULL,
			origin_source TEXT,
			title TEXT NOT NULL,
			url TEXT NOT NULL UNIQUE,
			summary TEXT,
			content TEXT,
			category TEXT NOT NULL,
			published_at DATETIME,
			fetched_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			read_status INTEGER DEFAULT 0,
			starred INTEGER DEFAULT 0,
			tags TEXT DEFAULT '',
			FOREIGN KEY(source_id) REFERENCES sources(id) ON DELETE CASCADE
		);`

		createLogsSQL := `
		CREATE TABLE IF NOT EXISTS fetch_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_id TEXT NOT NULL,
			started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			finished_at DATETIME,
			status TEXT NOT NULL,
			items_found INTEGER DEFAULT 0,
			items_added INTEGER DEFAULT 0,
			error_message TEXT,
			FOREIGN KEY(source_id) REFERENCES sources(id) ON DELETE CASCADE
		);`

		indices := []string{
			"CREATE INDEX IF NOT EXISTS idx_items_filter ON scraped_items(category, published_at DESC);",
			"CREATE INDEX IF NOT EXISTS idx_items_origin ON scraped_items(origin_source, published_at DESC);",
			"CREATE INDEX IF NOT EXISTS idx_items_read ON scraped_items(read_status, fetched_at DESC);",
			"CREATE INDEX IF NOT EXISTS idx_items_starred ON scraped_items(starred, fetched_at DESC) WHERE starred = 1;",
			"CREATE INDEX IF NOT EXISTS idx_logs_source ON fetch_logs(source_id, started_at DESC);",
		}

		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(createSourcesSQL); err != nil {
			return err
		}
		if _, err := tx.Exec(createItemsSQL); err != nil {
			return err
		}
		if _, err := tx.Exec(createLogsSQL); err != nil {
			return err
		}
		for _, idx := range indices {
			if _, err := tx.Exec(idx); err != nil {
				return err
			}
		}

		if err := tx.Commit(); err != nil {
			return err
		}

		if _, err := d.db.Exec("PRAGMA user_version = 1"); err != nil {
			return err
		}
		version = 1
	}

	if version < 2 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		// Add category column to sources table. We ignore errors if it already exists.
		_, _ = tx.Exec("ALTER TABLE sources ADD COLUMN category TEXT DEFAULT 'General'")

		if err := tx.Commit(); err != nil {
			return err
		}

		if _, err := d.db.Exec("PRAGMA user_version = 2"); err != nil {
			return err
		}
		version = 2
	}

	if version < 3 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		createAnalysesSQL := `
		CREATE TABLE IF NOT EXISTS ai_analyses (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			item_id INTEGER NOT NULL UNIQUE,
			ai_category TEXT NOT NULL,
			ai_subcategory TEXT,
			quality_score INTEGER NOT NULL,
			ai_summary TEXT,
			ai_comment TEXT,
			ai_tags TEXT,
			model_used TEXT,
			processed_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(item_id) REFERENCES scraped_items(id) ON DELETE CASCADE
		);`

		createDailyReportsSQL := `
		CREATE TABLE IF NOT EXISTS ai_daily_reports (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			report_date TEXT NOT NULL UNIQUE,
			title TEXT NOT NULL,
			content TEXT NOT NULL,
			total_items INTEGER DEFAULT 0,
			quality_items INTEGER DEFAULT 0,
			categories_summary TEXT,
			model_used TEXT,
			generated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`

		indices := []string{
			"CREATE INDEX IF NOT EXISTS idx_ai_category ON ai_analyses(ai_category, quality_score DESC);",
			"CREATE INDEX IF NOT EXISTS idx_ai_score ON ai_analyses(quality_score DESC, processed_at DESC);",
			"CREATE INDEX IF NOT EXISTS idx_ai_processed ON ai_analyses(processed_at DESC);",
		}

		if _, err := tx.Exec(createAnalysesSQL); err != nil {
			return err
		}
		if _, err := tx.Exec(createDailyReportsSQL); err != nil {
			return err
		}
		for _, idx := range indices {
			if _, err := tx.Exec(idx); err != nil {
				return err
			}
		}

		if err := tx.Commit(); err != nil {
			return err
		}

		if _, err := d.db.Exec("PRAGMA user_version = 3"); err != nil {
			return err
		}
		version = 3
	}

	if version < 4 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		createSettingsSQL := `
		CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`

		if _, err := tx.Exec(createSettingsSQL); err != nil {
			return err
		}

		if err := tx.Commit(); err != nil {
			return err
		}

		if _, err := d.db.Exec("PRAGMA user_version = 4"); err != nil {
			return err
		}
		version = 4
	}
	if version < 5 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		// Add report_type column to ai_daily_reports and rebuild UNIQUE constraint to (report_date, report_type).
		if _, err := tx.Exec(`
			CREATE TABLE ai_daily_reports_new (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				report_date TEXT NOT NULL,
				report_type TEXT NOT NULL DEFAULT 'daily',
				title TEXT NOT NULL,
				content TEXT NOT NULL,
				total_items INTEGER DEFAULT 0,
				quality_items INTEGER DEFAULT 0,
				categories_summary TEXT,
				model_used TEXT,
				generated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				UNIQUE(report_date, report_type)
			);
		`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO ai_daily_reports_new (id, report_date, report_type, title, content, total_items, quality_items, categories_summary, model_used, generated_at)
			SELECT id, report_date, 'daily', title, content, total_items, quality_items, categories_summary, model_used, generated_at FROM ai_daily_reports`); err != nil {
			return err
		}
		if _, err := tx.Exec(`DROP TABLE ai_daily_reports`); err != nil {
			return err
		}
		if _, err := tx.Exec(`ALTER TABLE ai_daily_reports_new RENAME TO ai_daily_reports`); err != nil {
			return err
		}

		if err := tx.Commit(); err != nil {
			return err
		}
		if _, err := d.db.Exec("PRAGMA user_version = 5"); err != nil {
			return err
		}
		version = 5
	}
	if version < 6 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		// Timestamps previously written from Go were bound as offset-bearing
		// local strings, while CURRENT_TIMESTAMP columns are naive UTC. Rewrite
		// every Go-written timestamp column as naive UTC so ordering and the
		// retention window compare consistently.
		if err := normalizeTimestampsToUTC(tx); err != nil {
			return err
		}

		if err := tx.Commit(); err != nil {
			return err
		}

		if _, err := d.db.Exec("PRAGMA user_version = 6"); err != nil {
			return err
		}
		version = 6
	}
	if version < 7 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		// Add metadata column to scraped_items for structured podcast/youtube attributes.
		_, _ = tx.Exec("ALTER TABLE scraped_items ADD COLUMN metadata TEXT DEFAULT '{}'")

		if err := tx.Commit(); err != nil {
			return err
		}

		if _, err := d.db.Exec("PRAGMA user_version = 7"); err != nil {
			return err
		}
		version = 7
	}
	if version < 8 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		// Per-run item details: trigger, roll-up counters, and the per-entry
		// text results that power the fetch-log screen and API.
		for _, column := range []string{
			"trigger_type TEXT DEFAULT 'manual'",
			"summary TEXT DEFAULT ''",
			"items_updated INTEGER DEFAULT 0",
			"items_skipped INTEGER DEFAULT 0",
			"items_failed INTEGER DEFAULT 0",
		} {
			if _, err := tx.Exec("ALTER TABLE fetch_logs ADD COLUMN " + column); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(`
			CREATE TABLE IF NOT EXISTS fetch_log_items (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				log_id INTEGER NOT NULL,
				source_id TEXT NOT NULL,
				item_id INTEGER,
				title TEXT DEFAULT '',
				url TEXT DEFAULT '',
				category TEXT DEFAULT '',
				status TEXT NOT NULL,
				reason TEXT DEFAULT '',
				error_stage TEXT DEFAULT '',
				texts TEXT DEFAULT '[]',
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY(log_id) REFERENCES fetch_logs(id) ON DELETE CASCADE
			);
		`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_log_items_log ON fetch_log_items(log_id, id);"); err != nil {
			return err
		}

		if _, err := tx.Exec("PRAGMA user_version = 8"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		version = 8
	}

	if version < 9 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		for _, column := range []string{
			"podcast_script TEXT DEFAULT ''",
			"audio_path TEXT DEFAULT ''",
			"audio_url TEXT DEFAULT ''",
			"audio_bytes INTEGER DEFAULT 0",
			"audio_duration INTEGER DEFAULT 0",
			"tts_provider TEXT DEFAULT ''",
			"tts_voice TEXT DEFAULT ''",
			"r2_report_url TEXT DEFAULT ''",
			"published_at DATETIME",
		} {
			_, _ = tx.Exec("ALTER TABLE ai_daily_reports ADD COLUMN " + column)
		}

		if _, err := tx.Exec("PRAGMA user_version = 9"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		version = 9
	}

	if version < 10 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`
			CREATE TABLE IF NOT EXISTS custom_feeds (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				icon TEXT DEFAULT '',
				filter_json TEXT NOT NULL DEFAULT '{}',
				sort_order INTEGER DEFAULT 0,
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
			);
		`); err != nil {
			return err
		}

		if _, err := tx.Exec(`
			CREATE TABLE IF NOT EXISTS curation_rules (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				name TEXT NOT NULL,
				enabled INTEGER DEFAULT 1,
				priority INTEGER DEFAULT 0,
				match_type TEXT NOT NULL,
				match_value TEXT NOT NULL,
				action TEXT NOT NULL,
				action_value TEXT DEFAULT '',
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
			);
		`); err != nil {
			return err
		}

		if _, err := tx.Exec(`
			CREATE TABLE IF NOT EXISTS user_feedback (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				item_id INTEGER NOT NULL,
				action TEXT NOT NULL,
				target_value TEXT DEFAULT '',
				created_at DATETIME DEFAULT CURRENT_TIMESTAMP
			);
		`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_feedback_item ON user_feedback(item_id, created_at DESC);"); err != nil {
			return err
		}

		for _, stmt := range []string{
			"ALTER TABLE ai_analyses ADD COLUMN relevance_score INTEGER DEFAULT 0",
			"ALTER TABLE ai_analyses ADD COLUMN rule_flags TEXT DEFAULT ''",
			"ALTER TABLE sources ADD COLUMN consecutive_failures INTEGER DEFAULT 0",
			"ALTER TABLE sources ADD COLUMN health_state TEXT DEFAULT 'ok'",
			"ALTER TABLE sources ADD COLUMN health_message TEXT DEFAULT ''",
			"ALTER TABLE scraped_items ADD COLUMN muted INTEGER DEFAULT 0",
		} {
			_, _ = tx.Exec(stmt)
		}

		if _, err := tx.Exec("PRAGMA user_version = 10"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		version = 10
	}

	if version < 11 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`
			CREATE TABLE IF NOT EXISTS task_logs (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				task_type TEXT NOT NULL,
				target TEXT DEFAULT '',
				trigger_type TEXT DEFAULT 'manual',
				status TEXT NOT NULL,
				summary TEXT DEFAULT '',
				error_message TEXT DEFAULT '',
				duration_ms INTEGER DEFAULT 0,
				started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
				finished_at DATETIME
			);
		`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_task_logs_type_started ON task_logs(task_type, started_at DESC);"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 11"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 12 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(`
		CREATE TABLE IF NOT EXISTS workspaces (
			id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE,
			goal TEXT NOT NULL, feed TEXT NOT NULL, archived INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE IF NOT EXISTS workspace_results (
			id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
			payload TEXT NOT NULL);
		CREATE INDEX IF NOT EXISTS workspace_history ON workspace_results(workspace_id,id);
		PRAGMA user_version = 12;`); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 13 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var exists int
		if err = tx.QueryRow("SELECT COUNT(*) FROM pragma_table_info('workspaces') WHERE name='daily_at'").Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			if _, err = tx.Exec("ALTER TABLE workspaces ADD COLUMN daily_at TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(`
 CREATE TABLE IF NOT EXISTS workspace_runs(id INTEGER PRIMARY KEY AUTOINCREMENT,workspace_id INTEGER NOT NULL REFERENCES workspaces(id),feed TEXT NOT NULL,slot TEXT,payload TEXT NOT NULL,UNIQUE(workspace_id,slot));
 CREATE INDEX IF NOT EXISTS workspace_runs_recent ON workspace_runs(workspace_id,feed,id);
 CREATE TABLE IF NOT EXISTS workspace_states(workspace_id INTEGER NOT NULL REFERENCES workspaces(id),item_id INTEGER NOT NULL REFERENCES scraped_items(id) ON DELETE CASCADE,state TEXT NOT NULL, PRIMARY KEY(workspace_id,item_id));
 PRAGMA user_version=13;`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 14 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var exists int
		if err = tx.QueryRow("SELECT COUNT(*) FROM pragma_table_info('workspaces') WHERE name='brief'").Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			if _, err = tx.Exec("ALTER TABLE workspaces ADD COLUMN brief TEXT NOT NULL DEFAULT '{}'"); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("PRAGMA user_version=14"); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 15 {
		if err := d.migrateObservations(15); err != nil {
			return err
		}
		version = 15
	}
	if version < 16 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS item_topic_keys(
			item_id INTEGER PRIMARY KEY REFERENCES scraped_items(id) ON DELETE CASCADE,
			event_key TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		) WITHOUT ROWID;`); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 16"); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 17 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS workspace_notes(
 workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 item_id INTEGER NOT NULL REFERENCES scraped_items(id) ON DELETE CASCADE,
 body TEXT NOT NULL,PRIMARY KEY(workspace_id,item_id)) WITHOUT ROWID;
 PRAGMA user_version=17;`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		version = 17
	}
	if version < 18 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS workspace_daily_boards(
 workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 day TEXT NOT NULL,
 payload TEXT NOT NULL,
 PRIMARY KEY(workspace_id,day)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS workspace_topic_feedback(
 workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 day TEXT NOT NULL,
 topic_id TEXT NOT NULL,
 verdict TEXT NOT NULL,
 updated_at INTEGER NOT NULL,
 PRIMARY KEY(workspace_id,day,topic_id)) WITHOUT ROWID;
PRAGMA user_version=18;`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 19 {
		if err := d.migrateObservations(19); err != nil {
			return err
		}
		version = 19
	}
	if version < 20 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var exists int
		if err = tx.QueryRow("SELECT COUNT(*) FROM pragma_table_info('item_topic_keys') WHERE name='parent_key'").Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			if _, err = tx.Exec("ALTER TABLE item_topic_keys ADD COLUMN parent_key TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
		// Older rows used the previous entity:event prompt. Drop the derived
		// cache so items are re-labeled with entity:subject:event.
		if _, err = tx.Exec("DELETE FROM item_topic_keys"); err != nil {
			return err
		}
		if _, err = tx.Exec("PRAGMA user_version = 20"); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		version = 20
	}
	if version < 21 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(`
CREATE TABLE IF NOT EXISTS workspace_templates (
	id TEXT PRIMARY KEY,
	workspace_id INTEGER NOT NULL DEFAULT 0,
	name TEXT NOT NULL,
	platform TEXT NOT NULL,
	format TEXT NOT NULL,
	payload TEXT NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS workspace_templates_ws ON workspace_templates(workspace_id, created_at DESC);
PRAGMA user_version = 21;`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 22 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(`
CREATE TABLE IF NOT EXISTS workspace_item_overrides(
 workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 item_id INTEGER NOT NULL REFERENCES scraped_items(id) ON DELETE CASCADE,
 action TEXT NOT NULL,
 updated_at INTEGER NOT NULL,
 PRIMARY KEY(workspace_id,item_id)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS workspace_topic_overrides(
 workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 item_id INTEGER NOT NULL REFERENCES scraped_items(id) ON DELETE CASCADE,
 group_key TEXT NOT NULL,
 updated_at INTEGER NOT NULL,
 PRIMARY KEY(workspace_id,item_id)
) WITHOUT ROWID;
PRAGMA user_version = 22;`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 23 {
		tx, err := d.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		// The feed lists and workspace materials always order by
		// COALESCE(published_at, fetched_at) DESC, id DESC. Without a matching
		// expression index SQLite sorts all 20k+ rows in a temp B-tree on every
		// list request (measured ~73-105ms vs 0.1ms with the index).
		if _, err = tx.Exec(`
CREATE INDEX IF NOT EXISTS idx_items_sort ON scraped_items(COALESCE(published_at, fetched_at) DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_items_source_sort ON scraped_items(source_id, COALESCE(published_at, fetched_at) DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_items_source_read ON scraped_items(source_id, read_status);
CREATE INDEX IF NOT EXISTS idx_items_fetched ON scraped_items(fetched_at DESC);
CREATE INDEX IF NOT EXISTS idx_logs_started ON fetch_logs(started_at);
PRAGMA user_version = 23;`); err != nil {
			return err
		}
		if err = compactLegacyWorkspaceRuns(tx); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// normalizeTimestampsToUTC rewrites every timestamp column that is written from
// Go (and therefore used to carry a local offset) as naive UTC, matching
// CURRENT_TIMESTAMP.
func normalizeTimestampsToUTC(tx *sql.Tx) error {
	for _, col := range []struct{ table, column string }{
		{"fetch_logs", "started_at"},
		{"fetch_logs", "finished_at"},
		{"scraped_items", "published_at"},
		{"tweets", "fetched_at"},
		{"xhs_notes", "fetched_at"},
		{"reddit_posts", "fetched_at"},
		{"extract_cache", "created_at"},
		{"extract_cache", "updated_at"},
	} {
		exists, err := tableExists(tx, col.table)
		if err != nil {
			return err
		}
		if !exists {
			// GORM-managed tables are created after this migration on fresh
			// databases and are empty, so there is nothing to normalise yet.
			continue
		}
		expr := fmt.Sprintf("datetime(replace(%s, ' +0000 UTC', ''))", col.column)
		if _, err := tx.Exec(fmt.Sprintf(
			"UPDATE %s SET %s = %s WHERE %s IS NOT NULL AND %s IS NOT NULL",
			col.table, col.column, expr, col.column, expr,
		)); err != nil {
			return err
		}
	}
	return nil
}

func tableExists(tx *sql.Tx, name string) (bool, error) {
	var n int
	err := tx.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name,
	).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
