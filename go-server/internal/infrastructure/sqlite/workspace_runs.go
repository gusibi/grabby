package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"go-server/internal/domain/curation"
)

// workspaceRunsKeep caps how many snapshots are returned with a board. They
// match the 30-row retention in RecordWorkspaceRun; older rows are trimmed to
// titles + counts by the caller, so keeping them is cheap.
const workspaceRunsKeep = 30

func (d *Database) WorkspaceRuns(id int64, feed string) ([]curation.Snapshot, error) {
	rows, err := d.rdb.Query("SELECT payload FROM workspace_runs WHERE workspace_id=? AND feed=? ORDER BY id DESC LIMIT ?", id, feed, workspaceRunsKeep)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []curation.Snapshot
	index := 0
	for rows.Next() {
		var raw string
		var run curation.Snapshot
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &run); err != nil {
			return nil, err
		}
		if run.GroupCount == 0 {
			run.GroupCount = len(run.Groups)
		}
		if index > 0 {
			// Legacy rows may still carry Metrics/Growth; trim them on read so
			// old databases get the smaller response without a migration.
			run = curation.CompactSnapshot(run)
		}
		runs = append(runs, run)
		index++
	}
	return runs, rows.Err()
}

func (d *Database) RecordWorkspaceRun(w curation.Workspace, run curation.Snapshot) error {
	run = curation.CompactSnapshot(run)
	raw, err := json.Marshal(run)
	if err != nil {
		return err
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var slot any
	if run.Trigger == "scheduled" {
		slot = run.At.Format("2006-01-02")
	}
	_, err = tx.Exec(`INSERT INTO workspace_runs(workspace_id,feed,slot,payload)
 SELECT id,?,?,? FROM workspaces WHERE id=? AND archived=0 AND feed=? AND daily_at=?
 ON CONFLICT(workspace_id,slot) DO NOTHING`, w.Scope(), slot, string(raw), w.ID, w.Feed, w.DailyAt)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`DELETE FROM workspace_runs WHERE workspace_id=? AND id NOT IN
 (SELECT id FROM workspace_runs WHERE workspace_id=? ORDER BY id DESC LIMIT 30)`, w.ID, w.ID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// compactLegacyWorkspaceRuns rewrites stored snapshots to the compact form in
// one migration pass. Payloads are only ~3MB today but every board load parsed
// all of them; shrinking them cuts both disk and per-request decode time.
func compactLegacyWorkspaceRuns(tx *sql.Tx) error {
	exists, err := tableExists(tx, "workspace_runs")
	if err != nil || !exists {
		return err
	}
	rows, err := tx.Query("SELECT id, payload FROM workspace_runs")
	if err != nil {
		return err
	}
	type update struct {
		id  int64
		raw string
	}
	var updates []update
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		var run curation.Snapshot
		if json.Unmarshal([]byte(raw), &run) != nil {
			continue
		}
		compact, err := json.Marshal(curation.CompactSnapshot(run))
		if err != nil || len(compact) >= len(raw) {
			continue
		}
		updates = append(updates, update{id: id, raw: string(compact)})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, u := range updates {
		if _, err := tx.Exec("UPDATE workspace_runs SET payload=? WHERE id=?", u.raw, u.id); err != nil {
			return err
		}
	}
	return nil
}

func (d *Database) WorkspaceStates(id int64) (map[int64]string, error) {
	rows, err := d.rdb.Query("SELECT item_id,state FROM workspace_states WHERE workspace_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[int64]string{}
	for rows.Next() {
		var key int64
		var status string
		if err = rows.Scan(&key, &status); err != nil {
			return nil, err
		}
		states[key] = status
	}
	return states, rows.Err()
}

func (d *Database) MarkWorkspaceTopic(id int64, u curation.TopicUpdate) error {
	switch u.State {
	case "", "adopted", "ignored", "done":
	default:
		return fmt.Errorf("unknown state")
	}
	if len(u.IDs) == 0 || len(u.IDs) > 200 {
		return fmt.Errorf("invalid topic")
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, key := range u.IDs {
		if u.State == "" {
			_, err = tx.Exec("DELETE FROM workspace_states WHERE workspace_id=? AND item_id=?", id, key)
		} else {
			_, err = tx.Exec("INSERT INTO workspace_states(workspace_id,item_id,state) VALUES(?,?,?) ON CONFLICT(workspace_id,item_id) DO UPDATE SET state=excluded.state", id, key, u.State)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
