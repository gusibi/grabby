package sqlite

import (
	"encoding/json"
	"fmt"
	"go-server/internal/domain/curation"
)

func (d *Database) WorkspaceRuns(id int64, feed string) ([]curation.Snapshot, error) {
	rows, err := d.db.Query("SELECT payload FROM workspace_runs WHERE workspace_id=? AND feed=? ORDER BY id DESC LIMIT 30", id, feed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []curation.Snapshot
	for rows.Next() {
		var raw string
		var run curation.Snapshot
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &run); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (d *Database) RecordWorkspaceRun(w curation.Workspace, run curation.Snapshot) error {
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

func (d *Database) WorkspaceStates(id int64) (map[int64]string, error) {
	rows, err := d.db.Query("SELECT item_id,state FROM workspace_states WHERE workspace_id=?", id)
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
