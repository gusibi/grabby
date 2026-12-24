package nativeui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type deskPosition struct {
	item, result  int64
	filter, stage int
	platform      string
	ideas, detail bool
}

func (d *workspaceState) currentTab() string {
	switch {
	case d.setupTab != "":
		return d.setupTab
	case d.weekly:
		return "week"
	case d.chat:
		return "chat"
	case d.showRuns:
		return "ops"
	case d.trash:
		return "trash"
	case d.archiveView:
		return "archive"
	case d.published:
		return "published"
	case d.history:
		return "history"
	case d.allTopics:
		return "topics"
	default:
		return "today"
	}
}

func (d *workspaceState) currentStage() string {
	switch d.currentTab() {
	case "history", "archive", "trash":
		return "create"
	case "published":
		return "review"
	case "sources", "config", "ops", "runs", "audit":
		return "setup"
	default:
		return "discover"
	}
}

func (d *workspaceState) countResults() (drafts, published, archives, trashed int) {
	for _, r := range d.results {
		if r.Trashed {
			trashed++
			continue
		}
		if !r.IsDraft() {
			archives++
			continue
		}
		if r.Link != "" {
			published++
		} else {
			drafts++
		}
	}
	return
}

func (d *workspaceState) rememberPage() {
	if d.pages == nil {
		d.pages = map[string]deskPosition{}
	}
	tab := d.currentTab()
	pos := deskPosition{filter: d.filter, stage: d.stage, platform: d.platform, ideas: d.onlyIdeas, detail: d.detail}
	if tab == "today" || tab == "topics" {
		list := d.topicList()
		if d.selected >= 0 && d.selected < len(list) {
			pos.item = d.topics[list[d.selected]].items[0].ID
		}
	} else if d.history && d.output >= 0 && d.output < len(d.results) {
		pos.result = d.results[d.output].ID
	}
	d.pages[tab] = pos
}

func (d *workspaceState) restorePage(tab string) {
	d.setTab(tab)
	pos := d.pages[tab]
	d.filter, d.stage, d.platform, d.onlyIdeas = pos.filter, pos.stage, pos.platform, pos.ideas
	if tab == "today" || tab == "topics" {
		for i, k := range d.topicList() {
			if slices.Contains(d.topics[k].ids(), pos.item) {
				d.selected = i
				d.detail = pos.detail
				break
			}
		}
	} else if d.history {
		for _, k := range d.resultList() {
			if d.results[k].ID == pos.result {
				d.output = k
				d.detail = pos.detail
				break
			}
		}
	}
}

func (d *workspaceState) navigate(tab string) {
	d.showActivity, d.showSources = false, false
	if tab == "runs" {
		tab = "ops"
	}
	if tab == d.currentTab() {
		return
	}
	from := d.currentTab()
	d.rememberPage()
	d.visibleLimit = 0
	if _, seen := d.pages[tab]; !seen && tab == "topics" && from == "today" {
		d.pages[tab] = deskPosition{item: d.pages[from].item}
	}
	d.restorePage(tab)
}

func (d *workspaceState) prepareDraftConfig() {
	if d.draft.ID == d.active.ID && d.draft.ID != 0 {
		return
	}
	d.previewKey = ""
	d.draft = d.active
	d.draft.Brief.Samples = append([]string(nil), d.active.Brief.Samples...)
	d.draft.Brief.Groups = append([]string(nil), d.active.Brief.Groups...)
	d.draft.Brief.SourceIDs = append([]string(nil), d.active.Brief.SourceIDs...)
	if w := d.active.Brief.Weights; w != nil {
		copied := *w
		d.draft.Brief.Weights = &copied
	}
	b := d.draft.Brief
	d.scopeAdvanced = b.Include != "" || b.Exclude != "" || b.Accounts != "" || len(b.SourceIDs) > 0 || d.draft.Feed != ""
}

func (a *App) deskNavigation() {
	d := &a.desk
	stage := d.currentStage()
	stages := []struct {
		id, tab, label string
		live           bool
	}{
		{"discover", "today", tr("1. Discover"), true},
		{"create", "history", tr("2. Create"), false},
		{"review", "published", tr("3. Review"), false},
		{"setup", "sources", tr("4. Setup"), false},
	}
	ui.Row().Style(s.Wrap(true), s.Gap(6), s.NoShrink(true), s.Padding(0, 0, 10, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Align(s.Center)).Children(func() {
		for _, st := range stages {
			st := st
			active := stage == st.id
			b := ui.ButtonBase().Style(
				s.Padding(6, 14),
				s.Radius(8),
				s.FontSize(13),
				s.FontWeight(600),
			).Disabled(d.editing || (d.active.Archived && st.live))
			if active {
				b.Style(s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent))
			} else {
				b.Style(s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover)))
			}
			b.Children(func() {
				ui.Text(st.label)
			}).OnClick(a.action(func() {
				target := st.tab
				if st.id == "setup" && d.active.Archived {
					target = "config"
				}
				if target == "config" {
					d.prepareDraftConfig()
				}
				d.navigate(target)
			}))
		}
	})
}

func (a *App) deskPageControls(narrow bool) {
	d := &a.desk
	stage := d.currentStage()
	tab := d.currentTab()

	switch stage {
	case "discover":
		if narrow && d.detail && (tab == "today" || tab == "topics") {
			return
		}
		ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			subtabs := []struct{ id, label string }{
				{"today", tr("Today’s picks")},
				{"topics", tr("All topics")},
				{"week", tr("Benchmarks")},
				{"chat", tr("AI discuss")},
			}
			for _, st := range subtabs {
				st := st
				pill(st.label, tab == st.id).OnClick(a.action(func() { d.navigate(st.id) }))
			}
			if tab == "today" || tab == "topics" {
				ui.Spacer().Style(s.Grow(1))
				options := d.stageOptions()
				label := tr("Find by status")
				if d.allTopics {
					label = options[d.stage]
				}
				selectInput(&label, options).Style(s.Width(146)).OnChange(a.action(func() {
					for i, opt := range options {
						if opt == label {
							d.openStage(i)
							return
						}
					}
				}))
			}
		})
		if tab == "topics" {
			ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				a.editorialFilters(narrow)
			})
		}
		if tab == "week" && strings.TrimSpace(d.active.Brief.Accounts) == "" && len(d.creators) == 0 {
			a.emptyBenchmarkCard()
		}

	case "create":
		drafts, _, archives, trashed := d.countResults()
		ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			pill(fmt.Sprintf("%s (%d)", tr("Drafts"), drafts), tab == "history").OnClick(a.action(func() { d.navigate("history") }))
			pill(fmt.Sprintf("%s (%d)", tr("Ideas & insights"), archives), tab == "archive").OnClick(a.action(func() { d.navigate("archive") }))
			if trashed > 0 || tab == "trash" {
				pill(fmt.Sprintf("%s (%d)", tr("Trash"), trashed), tab == "trash").OnClick(a.action(func() { d.navigate("trash") }))
			}
			ui.Spacer().Style(s.Grow(1))
			if !d.active.Archived && tab == "history" {
				quietButton(tr("New blank draft")).Disabled(d.managing).OnClick(a.action(func() { a.manageDraft(nil) }))
			}
		})

	case "review":
		_, published, _, _ := d.countResults()
		deskRow(func() {
			metaLabel(tr("Published posts · %d · Record performance metrics to guide future topics.", published))
		})

	case "setup":
		ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			if !d.active.Archived {
				srcLabel := tr("Sources (%d)", len(d.sources))
				if n := d.pluginSuggestedCount(); n > 0 {
					srcLabel += fmt.Sprintf(" · +%d", n)
				}
				pill(srcLabel, tab == "sources").OnClick(a.action(func() { d.navigate("sources") }))
			}
			pill(tr("Scope & goals"), tab == "config").OnClick(a.action(func() {
				d.prepareDraftConfig()
				d.navigate("config")
			}))
			if !d.active.Archived {
				pill(tr("Operations & logs"), tab == "ops").OnClick(a.action(func() { d.navigate("ops") }))
				pill(tr("Selection audit"), tab == "audit").OnClick(a.action(a.openSelectionAudit))
			}
		})
	}
}
