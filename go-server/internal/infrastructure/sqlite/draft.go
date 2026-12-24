package sqlite

import (
	"encoding/json"
	"fmt"
	"go-server/internal/domain/curation"
	"net/url"
	"strings"
	"time"
)

func (d *Database) WorkspaceScheduled(id int64, date string) (bool, error) {
	var done bool
	err := d.rdb.QueryRow("SELECT EXISTS(SELECT 1 FROM workspace_runs WHERE workspace_id=? AND slot=?)", id, date).Scan(&done)
	return done, err
}
func (d *Database) EditDraft(workspace int64, e curation.DraftEdit) (curation.Result, error) {
	var raw string
	var r curation.Result
	e.Link = strings.TrimSpace(e.Link)
	if e.Link != "" {
		u, err := url.Parse(e.Link)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return r, fmt.Errorf("请填写有效的 HTTP 或 HTTPS 发布链接")
		}
	}
	if len(e.Title) > 2000 || len(e.Draft) > 500000 || len(e.Link) > 4096 {
		return r, fmt.Errorf("稿件或链接过长")
	}
	err := d.rdb.QueryRow("SELECT payload FROM workspace_results WHERE workspace_id=? AND id=?", workspace, e.ID).Scan(&raw)
	if err != nil || json.Unmarshal([]byte(raw), &r) != nil || !r.IsDraft() || r.Revision != e.Revision {
		return r, fmt.Errorf("稿件不存在或已更新，请重新载入")
	}
	if e.Trash != nil {
		if r.Link != "" || r.Trashed == *e.Trash {
			return r, fmt.Errorf("仅可移动未发布草稿")
		}
		r.Trashed = *e.Trash
		e.Title, e.Draft, e.Link, e.Feedback = r.Title, r.Draft, r.Link, nil
	} else if r.Trashed {
		return r, fmt.Errorf("请先恢复草稿")
	}
	if r.Link != "" && e.Link != r.Link && len(r.Records) > 0 {
		return r, fmt.Errorf("已有手动表现记录，无法更换发布链接")
	}
	if e.Feedback != nil {
		m := e.Feedback
		if e.Link == "" || r.Link != e.Link || min(m.Views, m.Likes, m.Saves, m.Replies) < 0 || max(m.Views, m.Likes, m.Saves, m.Replies) > 1000000000000 {
			return r, fmt.Errorf("请核对发布链接和互动数值")
		}
		r.Records = append([]curation.Observation{{At: time.Now(), Metrics: curation.Metrics{Views: m.Views, Likes: m.Likes, Saves: m.Saves, Replies: m.Replies}}}, r.Records...)
		r.Records = r.Records[:min(100, len(r.Records))]
	}
	if e.Link != "" && r.Link != e.Link {
		now := time.Now()
		r.PublishedAt = &now
	}
	if e.Link == "" {
		r.PublishedAt = nil
	}
	r.Title = e.Title
	r.Draft = e.Draft
	r.Link = e.Link
	if strings.TrimSpace(e.Platform) != "" {
		r.Platform = strings.TrimSpace(e.Platform)
	}
	if strings.TrimSpace(e.Format) != "" {
		f := strings.TrimSpace(e.Format)
		if (curation.Result{Format: f}).IsDraft() {
			r.Format = f
		}
	}
	if e.TitleOptions != nil {
		r.TitleOptions = e.TitleOptions
	}
	if e.Checks != nil {
		r.Checks = e.Checks
	}
	if e.SentenceRefs != nil {
		r.SentenceRefs = e.SentenceRefs
	} else {
		// Manual edits keep only citations whose sentence is still present.
		r.SentenceRefs = curation.FilterSentenceRefs(r.SentenceRefs, r.Draft)
	}
	r.Revision++
	data, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	res, err := d.db.Exec("UPDATE workspace_results SET payload=? WHERE workspace_id=? AND id=? AND payload=? AND EXISTS(SELECT 1 FROM workspaces WHERE id=? AND archived=0)", string(data), workspace, e.ID, raw, workspace)
	if err != nil {
		return r, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return r, fmt.Errorf("稿件已更新或归档")
	}
	r.ID = e.ID
	return r, nil
}
