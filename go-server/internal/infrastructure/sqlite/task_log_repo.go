package sqlite

import (
	"database/sql"
	"strings"
	"time"
)

// TaskLog records one execution of daily report generation, TTS podcast synthesis,
// Cloudflare R2 publishing, or audio transcription.
type TaskLog struct {
	ID           int64      `json:"id"`
	TaskType     string     `json:"task_type"`    // "daily_report" | "tts_podcast" | "r2_publish" | "asr_transcribe"
	Target       string     `json:"target"`       // e.g. "2026-12-05 (daily)"
	TriggerType  string     `json:"trigger_type"` // "manual" | "scheduled" | "auto"
	Status       string     `json:"status"`       // "running" | "success" | "failed"
	Summary      string     `json:"summary"`
	ErrorMessage string     `json:"error_message"`
	DurationMS   int64      `json:"duration_ms"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

// StartTaskLog inserts a new running task log entry and returns its ID.
func (d *Database) StartTaskLog(taskType, target, triggerType string) (int64, error) {
	if strings.TrimSpace(triggerType) == "" {
		triggerType = "manual"
	}
	res, err := d.db.Exec(`
		INSERT INTO task_logs (task_type, target, trigger_type, status, started_at)
		VALUES (?, ?, ?, 'running', CURRENT_TIMESTAMP)
	`, strings.TrimSpace(taskType), strings.TrimSpace(target), strings.TrimSpace(triggerType))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FinishTaskLog updates a task log entry with its final status, summary, error, and duration.
func (d *Database) FinishTaskLog(id int64, status, summary, errMsg string, durationMS int64) error {
	if id <= 0 {
		return nil
	}
	_, err := d.db.Exec(`
		UPDATE task_logs
		SET status = ?,
		    summary = ?,
		    error_message = ?,
		    duration_ms = ?,
		    finished_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, status, summary, errMsg, durationMS, id)
	return err
}

// GetTaskLogs returns recent task execution logs, optionally filtered by task type and digest targets.
func (d *Database) GetTaskLogs(taskType string, targets []string, limit int) ([]TaskLog, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := `
        SELECT id, task_type, COALESCE(target, ''), COALESCE(trigger_type, 'manual'),
               status, COALESCE(summary, ''), COALESCE(error_message, ''),
               COALESCE(duration_ms, 0), started_at, finished_at
        FROM task_logs WHERE 1 = 1`
	args := make([]any, 0, 4)
	if taskType = strings.TrimSpace(taskType); taskType != "" && taskType != "all" {
		query += " AND task_type = ?"
		args = append(args, taskType)
	}
	if len(targets) == 2 {
		query += " AND ((task_type = 'daily_report' AND target = ?) OR (task_type IN ('tts_podcast', 'r2_publish') AND target = ?))"
		args = append(args, targets[0], targets[1])
	}
	query += " ORDER BY id DESC LIMIT ?"
	rows, err := d.rdb.Query(query, append(args, limit)...)

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []TaskLog
	for rows.Next() {
		var l TaskLog
		var finished sql.NullTime
		if err := rows.Scan(
			&l.ID, &l.TaskType, &l.Target, &l.TriggerType,
			&l.Status, &l.Summary, &l.ErrorMessage,
			&l.DurationMS, &l.StartedAt, &finished,
		); err != nil {
			return nil, err
		}
		if finished.Valid {
			t := finished.Time
			l.FinishedAt = &t
		}
		list = append(list, l)
	}
	return list, rows.Err()
}
