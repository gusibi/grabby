package nativeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"go-server/internal/domain/curation"
)

func stageLabels() []string {
	return []string{tr("Pending review"), tr("Adopted"), tr("Done"), tr("Ignored")}
}
func stageIndex(state string) int {
	for i, v := range deskStatuses {
		if v == state {
			return i
		}
	}
	return 0
}

func (d *workspaceState) setTab(tab string) {
	d.setupTab = ""
	if tab == "sources" || tab == "config" || tab == "ops" || tab == "audit" {
		d.setupTab = tab
	} else if tab == "runs" {
		d.setupTab = "ops"
	}
	d.trash = tab == "trash"
	d.weekly = tab == "week"
	d.allTopics = d.weekly || tab == "topics" || tab == "chat" || tab == "runs" || d.setupTab != ""
	d.published = tab == "published"
	d.archiveView = tab == "archive"
	d.history = d.trash || tab == "history" || d.published || d.archiveView
	d.selected = 0
	d.output = 0
	if tab == "today" {
		d.filter = 0
		d.stage = 0
		d.onlyIdeas = false
		d.platform = ""
	}
	d.chat = tab == "chat"
	d.showRuns = tab == "runs" || tab == "ops"
	d.detail = false
}
func (d *workspaceState) trend(t deskTopic) string {
	if len(d.runs) < 2 {
		return ""
	}
	if t.comparison == nil {
		return tr("New in this snapshot")
	}
	prefix := ""
	if t.comparison.Rank > 0 && t.rank != t.comparison.Rank {
		prefix = tr("Rank %+d · ", t.comparison.Rank-t.rank)
	}
	return prefix + tr("Items %+d · Sources %+d", len(t.items)-len(t.comparison.IDs), t.sources-t.comparison.Sources)
}
func (d *workspaceState) topicMeta(t deskTopic) string {
	meta := tr("%d sources (%d independent) · %d items · %d pts", t.sources, t.independent(), len(t.items), t.score) + "   " + timeAgo(t.latest)
	if t.status != "" {
		meta += "   " + stageLabels()[stageIndex(t.status)]
	}
	if len(d.runs) > 1 && (t.comparison == nil || len(t.items) != len(t.comparison.IDs) || t.sources != t.comparison.Sources || t.rank != t.comparison.Rank) {
		meta += "\n" + d.trend(t)
	}
	return meta
}
func (a *App) deskRuns() {
	d := &a.desk
	schedule := d.active.DailyAt
	if schedule == "" {
		schedule = tr("Off")
	}
	hint(tr("Daily refresh %s · 30 snapshots. Manual changes saved only when schedules are off.", schedule))
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(0, 0, 8, 0)).Children(func() {
			for i, r := range d.runs {
				cardSurface(12).Style(s.Padding(16), s.Gap(6)).Children(func() {
					label := tr("Manual snapshot")
					if r.Trigger == "view" {
						label = tr("Live preview")
					} else if r.Trigger == "scheduled" {
						label = tr("Scheduled snapshot")
					}
					deskTitle(r.At.Local().Format("2006-01-02 15:04:05") + "  ·  " + label)
					hint(tr("%d items · %d topics", r.Count, r.TopicTotal()))
					if i+1 < len(d.runs) {
						old := d.runs[i+1]
						hint(tr("Items %+d · Topics %+d", r.Count-old.Count, r.TopicTotal()-old.TopicTotal()))
					}
					var titles []string
					for _, g := range r.Groups[:min(3, len(r.Groups))] {
						titles = append(titles, g.Title)
					}
					ui.Text(strings.Join(titles, "   /   ")).Style(s.MaxLines(2), s.FontSize(13))
				})
			}
		})
	})
}
func (a *App) deskChat() {
	d := &a.desk
	ui.Column().Style(s.Grow(1), s.Gap(10), s.MaxWidth(820)).Children(func() {
		cardSurface(14).Style(s.Padding(14, 16), s.Gap(8)).Children(func() {
			hint(tr("Uses %d leading topics excluding ignored ones, your goal and up to four previous turns. Answers are saved.", len(d.chatIDs())))
			textArea(&d.question).Placeholder(tr("Ask about the evidence, differences or next steps…")).Style(s.Height(76))
			deskRow(func() {
				primaryButton(tr("Ask AI"), d.taskBusy()).OnClick(a.action(a.askDesk))
			})
		})
		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Gap(10), s.Padding(0, 0, 18, 0)).Children(func() {
				hasChat := false
				for _, r := range d.results {
					if r.Format != "chat" || r.Trashed {
						continue
					}
					hasChat = true
					cardSurface(12).Style(s.Padding(15), s.Gap(8)).Children(func() {
						deskTitle(r.Question)
						hint(r.Created.Local().Format("01-02 15:04") + " · " + r.Model)
						markdown.View(r.Draft, nil)
						for _, e := range r.Evidence {
							a.deskReference(Item{ID: e.ID, Title: e.Title, URL: e.URL, OriginSource: e.Source})
						}
					})
				}
				if !hasChat {
					hint(tr("No discussions yet. Ask AI to compare trends, find contrarian angles, or prioritize today’s topics."))
				}
			})
		})
	})
}
func (a *App) deskNeeds(t deskTopic) {
	d := &a.desk
	id := t.items[0].ID
	expanded := d.showComments && d.commentTopic == id
	deskRow(func() {
		pill(tr("Comment insights"), expanded).OnClick(a.action(func() {
			if d.commentTopic != id {
				if strings.TrimSpace(d.comments) != "" {
					for i, other := range d.topics {
						if other.items[0].ID == d.commentTopic {
							d.allTopics = true
							d.onlyIdeas = false
							d.platform = ""
							d.stage = 0
							d.filter = 0
							d.selected = i
							d.showComments = true
							d.detail = true
							break
						}
					}
					a.notifyErr(tr("Finish or clear the previous comments first."))
					return
				}
				d.comments = ""
				d.commentTopic = id
			}
			d.showComments = !expanded
		}))
	})
	if !expanded {
		return
	}
	ui.Column().Style(s.Padding(12), s.Radius(10), s.Background(bgSubtle()), s.Gap(8)).Children(func() {
		hint(tr("One comment per line. AI receives the comments and lead article excerpt. Only the analysis is saved."))
		if link := redditThreadURL(t); link != "" {
			deskRow(func() {
				quietButton(tr("Load Reddit comments")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
					if strings.TrimSpace(d.comments) != "" {
						a.notifyErr(tr("Clear the comment box before importing."))
						return
					}
					a.fetchDeskComments(link)
				}))
			})
		}
		textArea(&d.comments).Placeholder(tr("Paste up to 80 comments, 12,000 characters total")).Style(s.Height(104))
		deskRow(func() {
			primaryButton(tr("Extract needs and save"), d.taskBusy()).OnClick(a.action(func() {
				a.submitDesk(curation.Generation{WorkspaceID: d.active.ID, Format: "needs", ItemIDs: []int64{id}, Comments: d.comments})
			}))
		})
	})
}
