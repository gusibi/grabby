package workspace

import (
	"fmt"
	"sync"
	"time"
)

// TaskStep is one timestamped line in a workspace operation's execution log.
type TaskStep struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"` // info, ok, warn, error
	Message string    `json:"message"`
}

// TaskRecord captures live progress or a completed history entry for a workspace task.
type TaskRecord struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind"` // collect, cluster, ideas, draft, chat, needs
	Title      string     `json:"title"`
	Running    bool       `json:"running"`
	Step       string     `json:"step,omitempty"`
	Done       int        `json:"done,omitempty"`
	Total      int        `json:"total,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	ElapsedSec int        `json:"elapsed_sec"`
	Summary    string     `json:"summary,omitempty"`
	Error      string     `json:"error,omitempty"`
	Logs       []TaskStep `json:"logs,omitempty"`
}

// ActivitySnapshot is returned by GET /api/workspaces/:id/activity.
type ActivitySnapshot struct {
	Active  *TaskRecord  `json:"active,omitempty"`
	History []TaskRecord `json:"history"`
}

// ActivityTracker keeps in-memory live task progress and recent history per workspace.
type ActivityTracker struct {
	mu      sync.RWMutex
	seq     int64
	active  map[int64]*TaskRecord
	history map[int64][]TaskRecord
}

var defaultActivity = NewActivityTracker()

// DefaultActivity returns the process-wide workspace activity tracker.
func DefaultActivity() *ActivityTracker { return defaultActivity }

// NewActivityTracker creates an isolated activity tracker (useful in tests).
func NewActivityTracker() *ActivityTracker {
	return &ActivityTracker{
		active:  map[int64]*TaskRecord{},
		history: map[int64][]TaskRecord{},
	}
}

// Start begins tracking a new task for workspaceID and returns its task ID.
func (t *ActivityTracker) Start(workspaceID int64, kind, title, initialStep string, total int) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active[workspaceID] != nil && t.active[workspaceID].Running {
		return 0
	}
	t.seq++
	now := time.Now()
	rec := &TaskRecord{
		ID:        t.seq,
		Kind:      kind,
		Title:     title,
		Running:   true,
		Step:      initialStep,
		Total:     total,
		StartedAt: now,
		Logs:      []TaskStep{{At: now, Level: "info", Message: initialStep}},
	}
	t.active[workspaceID] = rec
	return rec.ID
}

// Update advances step text and progress counters on an active task.
func (t *ActivityTracker) Update(workspaceID, taskID int64, done, total int, step string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := t.active[workspaceID]
	if rec == nil || rec.ID != taskID {
		return
	}
	if done >= 0 {
		rec.Done = done
	}
	if total >= 0 {
		rec.Total = total
	}
	if step != "" {
		rec.Step = step
	}
}

// Log appends a timestamped step entry to an active task.
func (t *ActivityTracker) Log(workspaceID, taskID int64, level, format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := t.active[workspaceID]
	if rec == nil || rec.ID != taskID {
		return
	}
	msg := fmt.Sprintf(format, args...)
	rec.Logs = append(rec.Logs, TaskStep{At: time.Now(), Level: level, Message: msg})
	if len(rec.Logs) > 60 {
		rec.Logs = rec.Logs[len(rec.Logs)-60:]
	}
}

// Finish marks an active task completed or failed and archives it into history.
func (t *ActivityTracker) Finish(workspaceID, taskID int64, summary, errMsg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := t.active[workspaceID]
	if rec == nil || rec.ID != taskID {
		return
	}
	now := time.Now()
	rec.Running = false
	rec.FinishedAt = &now
	rec.ElapsedSec = max(0, int(now.Sub(rec.StartedAt).Seconds()))
	rec.Summary = summary
	rec.Error = errMsg
	if errMsg != "" {
		rec.Step = errMsg
		rec.Logs = append(rec.Logs, TaskStep{At: now, Level: "error", Message: errMsg})
	} else if summary != "" {
		rec.Step = summary
		rec.Logs = append(rec.Logs, TaskStep{At: now, Level: "ok", Message: summary})
	}
	clone := cloneRecord(*rec, now)
	hist := append([]TaskRecord{clone}, t.history[workspaceID]...)
	if len(hist) > 20 {
		hist = hist[:20]
	}
	t.history[workspaceID] = hist
	delete(t.active, workspaceID)
}

// Snapshot returns a copy of the active task (with live ElapsedSec) and recent history.
func (t *ActivityTracker) Snapshot(workspaceID int64) ActivitySnapshot {
	t.mu.RLock()
	defer t.mu.RUnlock()
	now := time.Now()
	var out ActivitySnapshot
	if rec := t.active[workspaceID]; rec != nil {
		c := cloneRecord(*rec, now)
		out.Active = &c
	}
	if list := t.history[workspaceID]; len(list) > 0 {
		out.History = make([]TaskRecord, len(list))
		for i, r := range list {
			out.History[i] = cloneRecord(r, now)
		}
	} else {
		out.History = []TaskRecord{}
	}
	return out
}

func cloneRecord(r TaskRecord, now time.Time) TaskRecord {
	if r.Running {
		r.ElapsedSec = max(0, int(now.Sub(r.StartedAt).Seconds()))
	}
	if len(r.Logs) > 0 {
		logs := make([]TaskStep, len(r.Logs))
		copy(logs, r.Logs)
		r.Logs = logs
	}
	return r
}
