package nativeui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

func newEditorialDesk() curation.Workspace {
	return curation.Workspace{DailyAt: "08:30", Brief: curation.Brief{EditorialFilter: item.EditorialFilter{Hours: 24}, Posts: 6, Articles: 1, Videos: 1}}
}
func (t deskTopic) growing() bool {
	return t.comparison != nil && (len(t.items) > len(t.comparison.IDs) || t.sources > t.comparison.Sources)
}
func (t deskTopic) onPlatform(platform string) bool {
	for _, it := range t.items {
		if curation.ReadMetrics(it.Metadata, it.URL).Platform == platform {
			return true
		}
	}
	return false
}
func (d *workspaceState) latestIdeas() *curation.Result {
	for i := range d.results {
		r := &d.results[i]
		if !d.onlyIdeas && !r.Created.IsZero() && d.updated.Sub(r.Created) > 24*time.Hour {
			continue
		}
		if r.Format == "ideas" && !r.Trashed {
			return r
		}
	}
	return nil
}
func (d *workspaceState) pitch(t deskTopic) *curation.Pitch {
	if r := d.latestIdeas(); r != nil {
		_, fresh := d.coverage(t)
		for i := range r.Pitches {
			for _, it := range t.items {
				if it.ID == r.Pitches[i].ItemID && (fresh == 0 || it.ID == fresh) {
					return &r.Pitches[i]
				}
			}
		}
	}
	return nil
}
func (d *workspaceState) written(t deskTopic) bool {
	known, _ := d.coverage(t)
	return known || t.status == "done"
}
func (a *App) openPitch(p curation.Pitch) {
	d := &a.desk
	for _, t := range d.topics {
		if !slices.Contains(t.ids(), p.ItemID) {
			continue
		}
		d.navigate("topics")
		d.filter = 0
		d.stage = 0
		d.onlyIdeas = false
		d.platform = ""
		if t.status == "ignored" {
			d.stage = 4
		}
		for i, index := range d.visible() {
			if d.topics[index].items[0].ID == t.items[0].ID {
				d.selected = i
				break
			}
		}
		d.detail = true
		d.angleID = t.items[0].ID
		d.angle = p.Title + " · " + p.Hook
		return
	}
	a.notifyErr(tr("This topic is outside the current scope. Open its saved source below."))
}
func (d *workspaceState) candidates() []int64 {
	var ids []int64
	seen := map[int64]bool{}
	var order []int
	if !d.allTopics {
		order = d.dailyPicks()
	}
	for i := range d.topics {
		order = append(order, i)
	}
	for _, index := range order {
		t := d.topics[index]
		known, fresh := d.coverage(t)
		if t.status == "done" || t.status == "ignored" || known && fresh == 0 || d.platform != "" && !t.onPlatform(d.platform) {
			continue
		}
		if fresh == 0 {
			fresh = t.items[0].ID
			if t.momentum > 0 && len(t.growth) > 0 {
				fresh = t.growth[0].ItemID
			}
		}
		if seen[fresh] {
			continue
		}
		seen[fresh] = true
		ids = append(ids, fresh)
		if len(ids) == 20 {
			break
		}
	}
	return ids
}
func (a *App) makeIdeas() {
	d := &a.desk
	ids := d.candidates()
	if len(ids) == 0 {
		a.notifyErr(tr("No unwritten topics in this scope."))
		return
	}
	a.submitDesk(curation.Generation{WorkspaceID: d.active.ID, Format: "ideas", ItemIDs: ids})
}
func metricText(m curation.Metrics) string {
	var parts []string
	if m.Views > 0 {
		parts = append(parts, tr("%s views", formatCount(m.Views)))
	}
	if m.Likes > 0 {
		parts = append(parts, tr("%s likes", formatCount(m.Likes)))
	}
	if m.Saves > 0 {
		parts = append(parts, tr("%s saves", formatCount(m.Saves)))
	}
	if m.Shares > 0 {
		parts = append(parts, tr("%s shares", formatCount(m.Shares)))
	}
	if m.Quotes > 0 {
		parts = append(parts, tr("%s quotes", formatCount(m.Quotes)))
	}
	if m.Score != 0 {
		parts = append(parts, tr("Score %d", m.Score))
	}
	if m.Replies > 0 {
		parts = append(parts, tr("%d replies", m.Replies))
	}
	return strings.Join(parts, " · ")
}
func (d *workspaceState) scopeText() string {
	b := d.active.Brief
	var parts []string
	for _, f := range d.feeds {
		if f.ID == d.active.Feed {
			parts = append(parts, f.Name)
		}
	}
	if len(b.Groups) > 0 {
		parts = append(parts, strings.Join(b.Groups, " / "))
	}
	if len(b.SourceIDs) > 0 {
		parts = append(parts, tr("+%d direct sources", len(b.SourceIDs)))
	}
	if len(parts) == 0 {
		parts = append(parts, tr("Entire library"))
	}
	if b.Include != "" {
		parts = append(parts, b.Include)
	}
	if b.Hours > 0 {
		parts = append(parts, tr("Past %dh", b.Hours))
	}
	return strings.Join(parts, " · ")
}
func (d *workspaceState) outputText() string {
	b := d.active.Brief
	if b.Total() == 0 {
		b = newEditorialDesk().Brief
	}
	return tr("%d posts · %d articles · %d videos", b.Posts, b.Articles, b.Videos)
}
func (d *workspaceState) why(t deskTopic) string {

	reason := tr("%d sources (%d independent) · %d items · %d pts", t.sources, t.independent(), len(t.items), t.score) + " · " + timeAgo(t.latest)
	parts := []string{}
	if t.sourceScore > 0 {
		parts = append(parts, tr("Sources +%d", t.sourceScore))
	}
	if t.quality > 0 {
		parts = append(parts, tr("Quality +%d", t.quality))
	}
	if t.recency > 0 {
		parts = append(parts, tr("Freshness +%d", t.recency))
	}
	if t.boost > 0 {
		parts = append(parts, tr("Benchmark +%d", t.boost))
	}
	if t.engagement > 0 {
		parts = append(parts, tr("Heat +%d", t.engagement))
	}
	if t.velocity > 0 {
		parts = append(parts, tr("Spread +%d", t.velocity))
	}
	if t.momentum > 0 {
		parts = append(parts, tr("Growth +%d", t.momentum))
	}
	if t.crossScore > 0 {
		parts = append(parts, tr("Cross-platform +%d", t.crossScore))
	}
	if len(parts) > 0 {
		reason += "\n" + tr("Score breakdown: %s", strings.Join(parts, " + "))
	}
	if p := d.pitch(t); p != nil {
		reason = p.Reason + "\n" + reason
	}
	if !t.firstPublished.IsZero() {
		stamp := t.firstPublished.Local().Format("01-02 15:04")
		if t.estimated {
			reason += "\n" + tr("Publication time unknown · first collected %s", stamp)
		} else {
			reason += "\n" + tr("Earliest publication in this topic · %s", stamp)
		}
	}
	if t.accelerating {
		reason += "\n" + tr("Last hour at least twice the preceding hourly pace")
	}
	if len(t.platforms) > 1 {
		reason += "\n" + tr("Mentions · %s", strings.Join(t.platforms, " / "))
	}
	if len(t.risingPlatforms) > 1 {
		reason += "\n" + tr("Measured growth on · %s", strings.Join(t.risingPlatforms, " / "))
	}
	if t.boost > 0 {
		reason += " · " + tr("Benchmark match +10")
	}
	if len(d.runs) > 1 {
		reason += "\n" + tr("Compared with %s", d.runs[1].At.Local().Format("01-02 15:04")) + " · " + d.trend(t)
	}
	if t.growing() {
		reason += "\n" + tr("More coverage since the last snapshot. Check the newest reports for a fresh angle.")
	} else if t.independent() > 1 {
		reason += "\n" + tr("Multiple independent sources cover this. Still check whether they cite the same original source.")
	} else if t.sources > 1 {
		reason += "\n" + tr("Several items cover this, but they likely share one origin or are reposts — not independent cross-confirmation.")
	} else {
		reason += "\n" + tr("Single source. Verify claims before writing.")
	}
	return reason
}
func (d *workspaceState) rankDelta(t deskTopic) string {
	if len(d.runs) < 2 {
		return "—"
	}
	if t.comparison == nil {
		return tr("New")
	}
	delta := t.comparison.Rank - t.rank
	if delta > 0 {
		return fmt.Sprintf("↑%d", delta)
	}
	if delta < 0 {
		return fmt.Sprintf("↓%d", -delta)
	}
	return "—"
}
