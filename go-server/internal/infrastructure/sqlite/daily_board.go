package sqlite

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go-server/internal/config"
	"go-server/internal/domain/curation"
)

// SaveDailyBoard persists the official daily board for (workspace_id, day).
// The first recorded board for a calendar day is frozen (INSERT OR IGNORE)
// so manual refreshes never overwrite or evict the daily record.
func (d *Database) SaveDailyBoard(b curation.DailyBoard) (bool, error) {
	if b.WorkspaceID <= 0 || strings.TrimSpace(b.Day) == "" {
		return false, fmt.Errorf("invalid daily board")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return false, err
	}
	tx, err := d.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT OR IGNORE INTO workspace_daily_boards(workspace_id,day,payload)
		SELECT id,?,? FROM workspaces WHERE id=? AND archived=0`, b.Day, string(raw), b.WorkspaceID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if _, err = tx.Exec(`DELETE FROM workspace_daily_boards WHERE workspace_id=? AND day NOT IN
		(SELECT day FROM workspace_daily_boards WHERE workspace_id=? ORDER BY day DESC LIMIT ?)`,
		b.WorkspaceID, b.WorkspaceID, config.RetentionDays()); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

// DailyBoards returns frozen daily boards within the configured retention
// window for a workspace, independent of subsequent scope/filter edits.
func (d *Database) DailyBoards(workspaceID int64) ([]curation.DailyBoard, error) {
	rows, err := d.rdb.Query(
		`SELECT payload FROM workspace_daily_boards WHERE workspace_id=? ORDER BY day DESC LIMIT ?`,
		workspaceID, config.RetentionDays(),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var boards []curation.DailyBoard
	for rows.Next() {
		var raw string
		var b curation.DailyBoard
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &b); err != nil {
			continue
		}
		boards = append(boards, b)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(boards) == 0 {
		return boards, nil
	}
	feedback, err := d.TopicFeedbackMap(workspaceID)
	if err == nil && len(feedback) > 0 {
		for i := range boards {
			for j := range boards[i].Picks {
				key := boards[i].Day + "|" + boards[i].Picks[j].TopicID
				if v, ok := feedback[key]; ok {
					boards[i].Picks[j].Verdict = v
				}
			}
		}
	}
	return boards, nil
}

// SaveTopicFeedback persists a user's post-hoc verdict ("worth", "irrelevant",
// or "" to clear) for a historical daily pick.
func (d *Database) SaveTopicFeedback(workspaceID int64, day, topicID, verdict string) error {
	verdict = strings.TrimSpace(verdict)
	switch verdict {
	case "", "worth", "irrelevant":
	default:
		return fmt.Errorf("invalid verdict")
	}
	if workspaceID <= 0 || strings.TrimSpace(day) == "" || strings.TrimSpace(topicID) == "" {
		return fmt.Errorf("invalid feedback key")
	}
	if verdict == "" {
		_, err := d.db.Exec(
			`DELETE FROM workspace_topic_feedback WHERE workspace_id=? AND day=? AND topic_id=?`,
			workspaceID, day, topicID,
		)
		return err
	}
	_, err := d.db.Exec(
		`INSERT INTO workspace_topic_feedback(workspace_id,day,topic_id,verdict,updated_at)
		 VALUES(?,?,?,?,?)
		 ON CONFLICT(workspace_id,day,topic_id) DO UPDATE SET verdict=excluded.verdict, updated_at=excluded.updated_at`,
		workspaceID, day, topicID, verdict, time.Now().Unix(),
	)
	return err
}

func (d *Database) TopicFeedbackMap(workspaceID int64) (map[string]string, error) {
	rows, err := d.rdb.Query(`SELECT day,topic_id,verdict FROM workspace_topic_feedback WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var day, topicID, verdict string
		if err = rows.Scan(&day, &topicID, &verdict); err != nil {
			return nil, err
		}
		out[day+"|"+topicID] = verdict
	}
	return out, rows.Err()
}
