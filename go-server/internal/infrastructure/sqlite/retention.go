package sqlite

import (
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"go-server/internal/config"
	"go-server/internal/domain/curation"
)

// CleanupOldData enforces the retention configured for the current install.
func (d *Database) CleanupOldData() error {
	return d.CleanupOldDataWithRetention(config.RetentionDays())
}

// CleanupOldDataWithRetention enforces the retention policy for collected
// content and operational history while preserving workspace data and every
// raw item that workspace data still depends on.
//
// Protected raw items:
//   - starred items (and all items in the same topic);
//   - items referenced by workspace results (drafts, published posts, chats,
//     pitches, citations and sentence evidence);
//   - items with workspace notes or an explicit include override;
//   - items marked adopted/done in a workspace, or kept on a daily board via
//     adopted/done/drafted status or a "worth" verdict;
//   - topic peers of any of the above, linked through item_topic_keys,
//     manual topic overrides, daily-board topic membership, workspace runs,
//     and workspace result topic IDs.
//
// Workspace rows themselves (results, notes, states, overrides, templates and
// workspaces) are never deleted. Old daily boards and run snapshots are pruned
// only when they are unused and no longer contain a protected item.
func (d *Database) CleanupOldDataWithRetention(days int) error {
	days = config.ClampRetentionDays(days)
	now := time.Now().UTC()
	cutoff := now.AddDate(0, 0, -days)
	cutoffTS := utcTimestamp(cutoff)
	cutoffDay := time.Now().AddDate(0, 0, -days).Format("2006-01-02")

	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	scan := &retentionScan{
		tx:        tx,
		dsu:       newRetentionDSU(),
		direct:    map[int64]struct{}{},
		eventKeys: map[string]int64{},
		topicKeys: map[string]int64{},
	}
	if err := scan.collect(cutoff, cutoffDay); err != nil {
		return err
	}
	protected := scan.protectedSet()

	if _, err := tx.Exec(`CREATE TEMP TABLE IF NOT EXISTS cleanup_protected_items(id INTEGER PRIMARY KEY)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM cleanup_protected_items`); err != nil {
		return err
	}
	if len(protected) > 0 {
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO cleanup_protected_items(id) VALUES(?)`)
		if err != nil {
			return err
		}
		for id := range protected {
			if id <= 0 {
				continue
			}
			if _, err := stmt.Exec(id); err != nil {
				stmt.Close()
				return err
			}
		}
		if err := stmt.Close(); err != nil {
			return err
		}
	}

	const staleItemCond = `
		fetched_at < ?
		AND starred = 0
		AND id NOT IN (SELECT id FROM temp.cleanup_protected_items)`

	// Clear feedback and AI scores first so no orphaned rows survive even if
	// foreign key cascades are disabled.
	if _, err := tx.Exec(`
		DELETE FROM user_feedback
		WHERE item_id IN (SELECT id FROM scraped_items WHERE `+staleItemCond+`)
	`, cutoffTS); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		DELETE FROM ai_analyses
		WHERE item_id IN (SELECT id FROM scraped_items WHERE `+staleItemCond+`)
	`, cutoffTS); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		DELETE FROM scraped_items
		WHERE `+staleItemCond+`
	`, cutoffTS); err != nil {
		return err
	}

	// Fetch logs are operational history; per-item details are larger and only
	// useful for a short debugging window.
	if _, err := tx.Exec(`
		DELETE FROM fetch_logs
		WHERE started_at < ?
	`, cutoffTS); err != nil {
		return err
	}
	detailDays := min(days, 7)
	detailCutoff := utcTimestamp(now.AddDate(0, 0, -detailDays))
	if _, err := tx.Exec(`
		DELETE FROM fetch_log_items
		WHERE log_id IN (SELECT id FROM fetch_logs WHERE started_at < ?)
	`, detailCutoff); err != nil {
		return err
	}

	// Operational history and caches that are neither collected items nor
	// workspace data. Compare with datetime() because GORM stores timestamps
	// with an RFC3339 shape while the hand-written tables use naive UTC.
	if _, err := tx.Exec(`DELETE FROM task_logs WHERE datetime(started_at) < datetime(?)`, cutoffTS); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM user_feedback WHERE datetime(created_at) < datetime(?)`, cutoffTS); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		DELETE FROM ai_daily_reports
		WHERE datetime(generated_at) < datetime(?)
		  AND (published_at IS NULL OR published_at = '')
		  AND COALESCE(r2_report_url, '') = ''
		  AND COALESCE(audio_path, '') = ''
		  AND COALESCE(audio_url, '') = ''
	`, cutoffTS); err != nil {
		return err
	}
	for _, stmt := range []string{
		`DELETE FROM extract_cache WHERE datetime(updated_at) < datetime(?)`,
		`DELETE FROM tweets WHERE datetime(fetched_at) < datetime(?)`,
		`DELETE FROM reddit_posts WHERE datetime(fetched_at) < datetime(?)`,
		`DELETE FROM xhs_notes WHERE datetime(fetched_at) < datetime(?)`,
		`DELETE FROM capture_logs WHERE datetime(created_at) < datetime(?)`,
		`DELETE FROM ai_usage WHERE datetime(created_at) < datetime(?)`,
	} {
		if _, err := tx.Exec(stmt, cutoffTS); err != nil {
			return err
		}
	}

	// Prune old recommendation history only when nothing on it is protected.
	for _, b := range scan.boards {
		if !b.old || b.used {
			continue
		}
		keep := false
		for _, id := range b.ids {
			if protected[id] {
				keep = true
				break
			}
		}
		if keep {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM workspace_daily_boards WHERE workspace_id=? AND day=?`, b.wsID, b.day); err != nil {
			return err
		}
	}
	for _, r := range scan.runs {
		if !r.old {
			continue
		}
		keep := false
		for _, id := range r.ids {
			if protected[id] {
				keep = true
				break
			}
		}
		if keep {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM workspace_runs WHERE id=?`, r.id); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	// Do not VACUUM here. It runs on the shared writer, blocks requests and
	// rewrites the whole database; freed pages are reused by later inserts.
	_, _ = d.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return nil
}

type retentionDSU struct {
	parent map[int64]int64
}

func newRetentionDSU() *retentionDSU {
	return &retentionDSU{parent: map[int64]int64{}}
}

func (u *retentionDSU) ensure(id int64) {
	if id <= 0 {
		return
	}
	if _, ok := u.parent[id]; !ok {
		u.parent[id] = id
	}
}

func (u *retentionDSU) find(id int64) int64 {
	u.ensure(id)
	for u.parent[id] != id {
		u.parent[id] = u.parent[u.parent[id]]
		id = u.parent[id]
	}
	return id
}

func (u *retentionDSU) union(a, b int64) {
	if a <= 0 || b <= 0 {
		return
	}
	ra, rb := u.find(a), u.find(b)
	if ra == rb {
		return
	}
	if ra < rb {
		u.parent[rb] = ra
	} else {
		u.parent[ra] = rb
	}
}

func (u *retentionDSU) unionAll(ids []int64) {
	var first int64
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if first == 0 {
			first = id
			u.ensure(id)
			continue
		}
		u.union(first, id)
	}
}

type retentionBoard struct {
	wsID int64
	day  string
	ids  []int64
	used bool
	old  bool
}

type retentionRun struct {
	id  int64
	ids []int64
	old bool
}

type retentionScan struct {
	tx        *sql.Tx
	dsu       *retentionDSU
	direct    map[int64]struct{}
	eventKeys map[string]int64
	topicKeys map[string]int64
	boards    []retentionBoard
	runs      []retentionRun
}

func (s *retentionScan) addIDs(ids ...int64) {
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		s.direct[id] = struct{}{}
		s.dsu.ensure(id)
	}
}

func (s *retentionScan) link(keys map[string]int64, key string, ids []int64) {
	key = strings.TrimSpace(key)
	if key == "" || len(ids) == 0 {
		return
	}
	var anchor int64
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		s.dsu.ensure(id)
		if anchor == 0 {
			anchor = id
		} else {
			s.dsu.union(anchor, id)
		}
	}
	if anchor == 0 {
		return
	}
	if prev, ok := keys[key]; ok && prev > 0 {
		s.dsu.union(prev, anchor)
	} else {
		keys[key] = anchor
	}
}

func (s *retentionScan) collect(cutoff time.Time, cutoffDay string) error {
	if err := s.collectItems(); err != nil {
		return err
	}
	if err := s.collectTopicKeys(); err != nil {
		return err
	}
	if err := s.collectOverrides(); err != nil {
		return err
	}
	if err := s.collectResults(); err != nil {
		return err
	}
	if err := s.collectDailyBoards(cutoffDay); err != nil {
		return err
	}
	if err := s.collectRuns(cutoff); err != nil {
		return err
	}
	return nil
}

func (s *retentionScan) collectItems() error {
	for _, query := range []string{
		`SELECT id FROM scraped_items WHERE starred = 1`,
		`SELECT item_id FROM workspace_notes`,
		`SELECT item_id FROM workspace_states WHERE state IN ('adopted','done','drafted')`,
		`SELECT item_id FROM workspace_item_overrides WHERE action = 'include'`,
		`SELECT item_id FROM workspace_topic_overrides`,
	} {
		rows, err := s.tx.Query(query)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			s.addIDs(id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}

func (s *retentionScan) collectTopicKeys() error {
	rows, err := s.tx.Query(`SELECT item_id, event_key FROM item_topic_keys WHERE TRIM(event_key) <> ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			return err
		}
		s.link(s.eventKeys, strings.ToLower(key), []int64{id})
	}
	return rows.Err()
}

func (s *retentionScan) collectOverrides() error {
	rows, err := s.tx.Query(`SELECT item_id, group_key FROM workspace_topic_overrides`)
	if err != nil {
		return err
	}
	defer rows.Close()
	groups := map[string]int64{}
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			return err
		}
		s.link(groups, key, []int64{id})
	}
	return rows.Err()
}

func (s *retentionScan) collectResults() error {
	rows, err := s.tx.Query(`SELECT payload FROM workspace_results`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return err
		}
		var r curation.Result
		if json.Unmarshal([]byte(raw), &r) != nil {
			continue
		}
		ids := make([]int64, 0, len(r.Evidence)+len(r.Pitches))
		for _, e := range r.Evidence {
			if e.ID > 0 {
				ids = append(ids, e.ID)
			}
		}
		for _, p := range r.Pitches {
			if p.ItemID > 0 {
				ids = append(ids, p.ItemID)
			}
		}
		for _, ref := range r.SentenceRefs {
			for _, e := range ref.Evidence {
				if e.ID > 0 {
					ids = append(ids, e.ID)
				}
			}
		}
		if len(ids) > 0 {
			s.addIDs(ids...)
			s.dsu.unionAll(ids)
		}
		if strings.TrimSpace(r.TopicID) != "" {
			s.link(s.topicKeys, r.TopicID, ids)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	return rows.Close()
}

func (s *retentionScan) collectDailyBoards(cutoffDay string) error {
	feedback := map[string]string{}
	rows, err := s.tx.Query(`SELECT workspace_id, day, topic_id, verdict FROM workspace_topic_feedback`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var wsID int64
		var day, topicID, verdict string
		if err := rows.Scan(&wsID, &day, &topicID, &verdict); err != nil {
			rows.Close()
			return err
		}
		feedback[retentionFeedbackKey(wsID, day, topicID)] = verdict
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	rows, err = s.tx.Query(`SELECT workspace_id, day, payload FROM workspace_daily_boards`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var wsID int64
		var day, raw string
		if err := rows.Scan(&wsID, &day, &raw); err != nil {
			return err
		}
		var b curation.DailyBoard
		if json.Unmarshal([]byte(raw), &b) != nil {
			continue
		}
		rec := retentionBoard{wsID: wsID, day: day, old: retentionDayOld(day, cutoffDay)}
		for _, p := range b.Picks {
			ids := make([]int64, 0, len(p.ItemIDs)+len(p.Evidence))
			for _, id := range p.ItemIDs {
				if id > 0 {
					ids = append(ids, id)
				}
			}
			for _, e := range p.Evidence {
				if e.ID > 0 {
					ids = append(ids, e.ID)
				}
			}
			if len(ids) > 0 {
				s.dsu.unionAll(ids)
				s.link(s.eventKeys, strings.ToLower(p.EventKey), ids)
				s.link(s.topicKeys, p.TopicID, ids)
				rec.ids = append(rec.ids, ids...)
			}
			verdict := p.Verdict
			if v, ok := feedback[retentionFeedbackKey(wsID, day, p.TopicID)]; ok && v != "" {
				verdict = v
			}
			used := p.Status == "adopted" || p.Status == "done" || p.Status == "drafted" || verdict == "worth"
			if used {
				rec.used = true
				s.addIDs(ids...)
			}
		}
		s.boards = append(s.boards, rec)
	}
	return rows.Err()
}

func (s *retentionScan) collectRuns(cutoff time.Time) error {
	rows, err := s.tx.Query(`SELECT id, payload FROM workspace_runs`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		var run curation.Snapshot
		if json.Unmarshal([]byte(raw), &run) != nil {
			continue
		}
		rec := retentionRun{id: id, old: !run.At.IsZero() && run.At.Before(cutoff)}
		for _, g := range run.Groups {
			if len(g.IDs) == 0 {
				continue
			}
			s.dsu.unionAll(g.IDs)
			rec.ids = append(rec.ids, g.IDs...)
		}
		s.runs = append(s.runs, rec)
	}
	return rows.Err()
}

func (s *retentionScan) protectedSet() map[int64]bool {
	roots := map[int64]bool{}
	for id := range s.direct {
		roots[s.dsu.find(id)] = true
	}
	out := make(map[int64]bool, len(s.dsu.parent))
	for id := range s.dsu.parent {
		if roots[s.dsu.find(id)] {
			out[id] = true
		}
	}
	return out
}

func retentionFeedbackKey(wsID int64, day, topicID string) string {
	return strconv.FormatInt(wsID, 10) + "|" + day + "|" + topicID
}

func retentionDayOld(day, cutoffDay string) bool {
	day = strings.TrimSpace(day)
	if len(day) < 10 || len(cutoffDay) < 10 {
		return false
	}
	return day[:10] <= cutoffDay[:10]
}
