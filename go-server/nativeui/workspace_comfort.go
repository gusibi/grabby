package nativeui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go-server/internal/domain/curation"
)

type topicNote struct {
	body                  string
	saving, dirty, failed bool
	timer                 *time.Timer
}

func (d *workspaceState) noteFor(t deskTopic) (int64, *topicNote) {
	if d.notes == nil {
		d.notes = map[int64]*topicNote{}
	}
	for _, it := range t.items {
		if n := d.notes[it.ID]; n != nil && n.body != "" {
			return it.ID, n
		}
	}
	id := t.items[0].ID
	if d.notes[id] == nil {
		d.notes[id] = &topicNote{}
	}
	return id, d.notes[id]
}

func (a *App) queueNote(id int64, n *topicNote) {
	n.dirty = true
	if n.timer != nil {
		n.timer.Stop()
	}
	n.timer = time.AfterFunc(350*time.Millisecond, func() { a.post(func() { a.flushNote(id, n) }) })
}

func (a *App) flushNote(id int64, n *topicNote) {
	d := &a.desk
	if d.notes[id] != n || n.saving || !n.dirty {
		return
	}
	n.saving, n.dirty, n.failed = true, false, false
	body, ws := n.body, d.active.ID
	go func() {
		err := a.client.post(fmt.Sprintf("/api/workspaces/%d/notes", ws), map[string]any{"item": id, "body": body}, nil)
		a.post(func() {
			n.saving = false
			if n.dirty {
				a.flushNote(id, n)
				return
			}
			if err != nil {
				n.failed = true
				a.notifyErr(err.Error())
			}
		})
	}()
}

func (d *workspaceState) taskBusy() bool {
	return d.busy || d.collecting || d.clustering || d.generating
}

func (a *App) scopePreview() {
	d := &a.desk
	key := "scope:" + d.draft.Scope()
	if key != d.previewKey && a.win != nil {
		d.previewKey = key
		d.previewText = tr("Checking local matches…")
		if d.previewTimer != nil {
			d.previewTimer.Stop()
		}
		w := curation.Workspace{Feed: d.draft.Feed}
		w.Brief.EditorialFilter = d.draft.Brief.EditorialFilter
		w.Brief.Groups = slices.Clone(w.Brief.Groups)
		w.Brief.SourceIDs = slices.Clone(w.Brief.SourceIDs)
		seq := d.seq
		var timer *time.Timer
		timer = time.AfterFunc(350*time.Millisecond, func() {
			var v struct{ Items, Sources int }
			err := a.client.post("/api/workspaces/preview", w, &v)
			a.post(func() {
				if d.seq != seq || d.previewTimer != timer {
					return
				}
				switch {
				case err != nil:
					d.previewText = tr("Preview unavailable. Check the selected channel.")
				case v.Items == 0:
					d.previewText = tr("No matches. Try a longer window or fewer keywords.")
				default:
					d.previewText = tr("Preview · %d items from %d sources (up to 200)", v.Items, v.Sources)
				}
			})
		})
		d.previewTimer = timer
	}
	if d.previewText != "" {
		hint(d.previewText)
	}
}

func paidMode(mode string) bool { return mode == "x" || mode == "rednote" || mode == "douyin" }

var usdCap = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,6})?$`)

func (d *workspaceState) quickBudget(mode string) (string, bool) {
	if !paidMode(mode) {
		return "0", true
	}
	cap := strings.TrimSpace(d.quickCost)
	v, err := strconv.ParseFloat(cap, 64)
	return cap, d.quickPaid && usdCap.MatchString(cap) && err == nil && v > 0
}

// A nil result creates a blank draft. Moving an existing draft is reversible.
func (a *App) manageDraft(r *curation.Result) {
	d := &a.desk
	if d.managing || d.active.Archived {
		return
	}
	seq := d.seq
	path := fmt.Sprintf("/api/workspaces/%d/", d.active.ID)
	var edit *curation.DraftEdit
	if r != nil {
		if d.savingDrafts() {
			return
		}
		trash := !r.Trashed
		edit = &curation.DraftEdit{ID: r.ID, Revision: r.Revision, Trash: &trash}
		path += "edit"
	} else {
		path += "drafts"
	}
	d.managing = true
	go func() {
		var saved curation.Result
		err := a.client.post(path, edit, &saved)
		a.post(func() {
			if seq != d.seq {
				return
			}
			d.managing = false
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			if edit == nil {
				d.results = append([]curation.Result{saved}, d.results...)
				if d.history && !d.trash && !d.archiveView && !d.published {
					d.output = 0
					d.detail = true
				} else {
					d.output++
					d.readyID = saved.ID
				}
				return
			}
			for i, v := range d.results {
				if v.ID == saved.ID {
					d.results[i] = saved
					delete(d.saves, v.ID)
					if d.history && d.output == i {
						d.detail = false
					}
					break
				}
			}
			if !saved.Trashed {
				d.readyID = saved.ID
			} else if d.readyID == saved.ID {
				d.readyID = 0
			}
		})
	}()
}
