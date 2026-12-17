package sqlite

import (
	"time"
)

// CaptureLog records one on-demand capture action (page extraction, screenshot,
// platform adapter fetch, page script / in-page request / intercept) so the
// desktop app can show what was grabbed, when, and how much came back.
//
// Subscription runs keep their richer per-item log in fetch_logs; this table is
// the lightweight activity log for everything else, and only stores metadata
// (never page bodies or item contents).
type CaptureLog struct {
	ID           int64     `gorm:"primaryKey;column:id" json:"id"`
	Action       string    `gorm:"column:action" json:"action"`
	Target       string    `gorm:"column:target" json:"target"`
	Title        string    `gorm:"column:title" json:"title"`
	Status       string    `gorm:"column:status" json:"status"` // success | error
	Summary      string    `gorm:"column:summary" json:"summary"`
	Count        int       `gorm:"column:count" json:"count"`
	ErrorMessage string    `gorm:"column:error_message" json:"error_message"`
	DurationMS   int64     `gorm:"column:duration_ms" json:"duration_ms"`
	CreatedAt    time.Time `gorm:"column:created_at" json:"created_at"`
}

// TableName pins the table name (GORM would otherwise pluralize the struct).
func (CaptureLog) TableName() string { return "capture_logs" }

// InsertCaptureLog appends one capture activity record.
func (d *Database) InsertCaptureLog(entry CaptureLog) error {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	} else {
		entry.CreatedAt = entry.CreatedAt.UTC()
	}
	return d.gorm.Create(&entry).Error
}

// GetCaptureLogs returns the most recent capture activity records first.
func (d *Database) GetCaptureLogs(limit int) ([]CaptureLog, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows := make([]CaptureLog, 0, limit)
	if err := d.gorm.Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
