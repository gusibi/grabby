package nativeui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"go-server/internal/domain/curation"
)

// deskVisiblePage is how many topic cards "All topics" renders before the
// Load more button. Building 480 cards on each render was a main freeze cause.
const deskVisiblePage = 40

func deskTitle(label string) { ui.Text(label).Style(s.FontSize(16), s.FontWeight(650), s.MaxLines(3)) }
func deskRow(fn func())      { ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(fn) }

// deskBusyBanner renders the running-task strip. It lives in its own Dynamic
// subscribed to activityRevision so 1s progress polls update only this row.
func (a *App) deskBusyBanner() {
	d := &a.desk
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 10), s.Radius(8), s.Background(warm())).Children(func() {
		ui.Spinner()
		note := d.statusNote
		if d.activity.Active != nil && d.activity.Active.Running {
			act := d.activity.Active
			note = orDefault(act.Step, act.Title)
			if act.ElapsedSec > 0 {
				note += fmt.Sprintf(" · %ds", act.ElapsedSec)
			}
		}
		if note == "" {
			note = tr("Refreshing workspace…")
		}
		ui.Text(note).Style(s.FontSize(12), s.TextColor(orange()), s.FontWeight(600), s.Grow(1), s.MaxLines(1))
		if d.currentTab() != "ops" {
			quietButton(tr("View details")).Style(s.FontSize(11)).OnClick(a.action(func() { d.navigate("ops") }))
		}
	})
}

func (a *App) workspacePage() ui.Element {
	d := &a.desk
	width := min(a.contentWidth(), float32(pageMaxWidth))
	narrow := width < 780
	return ui.Column().Style(s.Grow(1), s.Padding(12, 20), s.Gap(10)).Children(func() {
		if d.busy && len(d.list) == 0 {
			ui.Spinner()
			hint(tr("Working…"))
			return
		}
		if len(d.list) > 0 {
			a.deskNavigation()
		}
		if d.editing {
			a.deskEditor()
			return
		}
		if len(d.list) == 0 {
			a.deskWelcome()
			return
		}

		// Row 2: Compact workspace context bar (switcher + primary sync) + unified freshness strip
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				labels := []string{}
				current := ""
				for _, w := range d.list {
					name := w.Name
					if w.Archived {
						name = tr("Archived workspace · %s", name)
					}
					labels = append(labels, name)
					if w.ID == d.active.ID {
						current = name
					}
				}
				selectInput(&current, labels).Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(240)).OnChange(a.action(func() {
					for i, label := range labels {
						if current == label {
							a.loadDesk(d.list[i].ID)
							return
						}
					}
				}))
				iconButton(iconPlus, tr("New workspace")).Tooltip(tr("Create a new workspace")).OnClick(a.action(func() {
					d.draft = newEditorialDesk()
					d.scopeAdvanced = false
					d.editing = true
				}))
				ui.Spacer().Style(s.Grow(1))
				if !d.active.Archived {
					collectTip := tr("Fetch the latest posts and engagement counters from enabled sources in this workspace (up to 25 per batch), then re-rank topics.")
					if len(d.topics) == 0 && d.currentStage() == "discover" {
						primaryButton(tr("Fetch sources"), d.taskBusy()).Tooltip(collectTip).OnClick(a.action(a.collectDesk))
					} else {
						quietButtonDisabled(tr("Fetch sources"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(collectTip).OnClick(a.action(a.collectDesk))
					}
					if d.count > 0 && d.clusteredCount < d.count {
						quietButtonDisabled(tr("AI cluster (%d/%d)", d.clusteredCount, d.count), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(12)).Tooltip(tr("Merge duplicate and cross-lingual coverage of the same story into one topic. Runs in batches of up to 60 (~20-40s, one model call per batch); you can stop and continue later.")).OnClick(a.action(a.clusterDesk))
					}
					rerankTip := tr("Recalculate local topic clustering, scores, and growth from already-stored items without fetching from the network.")
					iconTextButton(iconRefresh, tr("Re-rank")).Disabled(d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(rerankTip).OnClick(a.action(func() { a.openDesk(d.active.ID, true) }))
				}
			})
			a.freshnessStrip()
		})

		// Row 3: Stage-specific sub-navigation and controls
		a.deskPageControls(narrow)

		// Inline status banners (undo, unsaved notes, ready AI results, running tasks, errors)
		if change := d.undoTopic; change != nil && d.currentStage() == "discover" && !d.chat && !d.weekly {
			ui.Row().Style(s.Padding(6, 10), s.Background(warm()), s.Radius(8), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(stageLabels()[stageIndex(change.after)]+" · "+change.title).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12))
				quietButton(tr("Undo action")).Disabled(d.marking).OnClick(a.action(func() { a.saveTopicChange(*change, true) }))
				quietButton(tr("Dismiss")).OnClick(a.action(func() { d.undoTopic = nil }))
			})
		}
		for id, n := range d.notes {
			if n.failed {
				deskRow(func() {
					quietButton(tr("Note not saved · retry")).OnClick(a.action(func() { a.queueNote(id, n) }))
				})
				break
			}
		}
		for i, r := range d.results {
			if d.readyID != 0 && r.ID == d.readyID {
				ui.Row().Style(s.Padding(6, 10), s.Background(warm()), s.Radius(8), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(tr("Open saved result · %s", truncate(r.Title, 42))).Style(s.FontSize(12.5), s.FontWeight(600), s.Grow(1), s.MaxLines(1))
					quietButton(tr("Open")).OnClick(a.action(func() {
						if len(r.Pitches) > 0 {
							d.navigate("today")
							d.selected = 0
							d.detail = false
							d.onlyIdeas = true
						} else {
							if r.IsDraft() {
								d.navigate("history")
							} else {
								d.navigate("archive")
							}
							d.output = i
							d.detail = true
						}
						d.readyID = 0
					}))
					quietButton(tr("Dismiss")).OnClick(a.action(func() { d.readyID = 0 }))
				})
				break
			}
		}
		if d.busy || d.collecting || d.clustering || d.generating || d.statusNote != "" || (d.activity.Active != nil && d.activity.Active.Running) {
			ui.Dynamic(func() {
				a.viewRevision.Get()
				if a.activityRevision != nil {
					a.activityRevision.Get()
				}
				a.deskBusyBanner()
			})
		} else if d.collectSummary != "" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(5, 10), s.Radius(8), s.Background(bgSubtle())).Children(func() {
				ui.Text(d.collectSummary).Style(s.FontSize(12), s.TextColor(textSoft()), s.Grow(1), s.MaxLines(1))
				quietButton(tr("Selection audit")).Style(s.FontSize(11)).OnClick(a.action(a.openSelectionAudit))
				quietButton(tr("Logs")).Style(s.FontSize(11)).OnClick(a.action(func() { d.navigate("ops") }))
				quietButton(tr("Dismiss")).Style(s.FontSize(11)).OnClick(a.action(func() { d.collectSummary = "" }))
			})
		}
		if d.err != "" {
			hint(d.err)
		}
		a.quickAddSourceModal()

		// Stage 4: Setup views
		switch d.setupTab {
		case "sources":
			a.deskSourcesPage()
			return
		case "config":
			a.deskEditor()
			return
		case "ops":
			a.deskOpsPage()
			return
		case "audit":
			a.deskAuditPage()
			return
		}

		// Stage 1 special sub-views: Benchmarks & AI Discuss
		if d.weekly {
			if strings.TrimSpace(d.active.Brief.Accounts) == "" && len(d.creators) == 0 {
				return
			}
			a.benchmarkWeek()
			return
		}
		if d.chat {
			a.deskChat()
			return
		}

		// Stage 1: Discover headers (Today's picks / All topics)
		if !d.active.Archived && d.err == "" && !d.history && (!narrow || !d.detail) {
			a.workspaceAlertsBanner()
			a.clusterStatusBanner()
			if d.allTopics {
				a.editorialHeader(narrow)
			} else {
				a.dailyHeader()
				if d.historyDay != "" {
					a.historicalDailyBoardView()
					return
				}
				a.persistentTodosSection()
			}
			a.unmatchedBenchmarks()
		}
		if narrow && d.detail {
			deskRow(func() {
				quietButton(tr("Back to list")).OnClick(a.action(func() { d.detail = false }))
			})
		}

		visible := d.visible()
		if !d.allTopics && !d.history {
			visible = d.dailyPicks()
		}
		if !d.history && d.freshHome() && len(visible) > 0 {
			a.firstRunHome(visible)
			return
		}
		if d.selected >= len(visible) {
			d.selected = 0
		}
		entries := d.resultList()
		if d.history && len(entries) > 0 {
			found := false
			for _, idx := range entries {
				if d.output == idx {
					found = true
				}
			}
			if !found {
				d.output = entries[0]
			}
		}

		// Empty states for Create / Review
		if d.history && len(entries) == 0 {
			if d.trash {
				emptyState(tr("Trash is empty."), tr("Deleted drafts stay here so you can restore them anytime."))
				return
			}
			if d.published {
				emptyState(tr("No published posts yet"), tr("Record a link in the writing desk."))
				return
			}
			if d.archiveView {
				emptyState(tr("No saved ideas or insights yet"), tr("Generate ideas or extract comment insights in Discover to save them here."))
				return
			}
			emptyState(tr("No drafts yet"), tr("Generated drafts will appear here."))
			return
		}

		// Empty states for Discover (Checklist vs Filtered)
		if !d.history && len(visible) == 0 {
			if len(d.topics) == 0 {
				a.deskEmptyChecklist()
				return
			}
			cardSurface(14).Style(s.Padding(20), s.Gap(10), s.MaxWidth(560)).Children(func() {
				if d.allTopics && d.stage != 0 {
					deskTitle(tr("No matching topics in this view."))
					deskRow(func() {
						quietButton(tr("Show active topics")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { d.openStage(0) }))
					})
				} else {
					deskTitle(tr("No matching topics. Change the filter or source."))
					deskRow(func() {
						quietButton(tr("Reset filters")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
							d.filter = 0
							d.platform = ""
							d.onlyIdeas = false
							d.stage = 0
						}))
						quietButton(tr("Go to Setup")).OnClick(a.action(func() { d.navigate("sources") }))
					})
				}
			})
			return
		}

		// Two-pane Master / Detail view
		ui.Row().Style(s.Grow(1), s.Align(s.Stretch), s.Gap(16)).Children(func() {
			if !narrow || !d.detail {
				rail := ui.Column().Style(s.MinWidth(0))
				if narrow {
					rail.Style(s.Grow(1))
				} else {
					rail.Style(s.Width((width - 56) * 0.54))
				}
				rail.Children(func() {
					ui.ScrollView().Style(s.Grow(1)).Children(func() {
						ui.Column().Style(s.Gap(5), s.Padding(0, 4, 18, 0)).Children(func() {
							if d.history {
								for _, i := range entries {
									r := d.results[i]
									meta := strings.TrimSpace(r.Platform + " " + r.Created.Local().Format("2006-01-02 15:04"))
									if r.Model != "" {
										meta += " · " + r.Model
									}
									if d.published && len(r.Records) > 0 {
										meta += " · " + tr("%s views", formatCount(r.Records[0].Metrics.Views))
									}
									a.deskEntry(i, orDefault(r.Title, tr("Draft title")), meta, d.output == i)
								}
								return
							}
							shown := visible
							if d.allTopics {
								limit := d.visibleLimit
								if limit <= 0 {
									limit = deskVisiblePage
								}
								if len(shown) > limit {
									shown = shown[:limit]
								}
							}
							for i, index := range shown {
								t := d.topics[index]
								a.editorialEntry(i, t)
							}
							if d.allTopics && len(visible) > len(shown) {
								next := len(shown) + deskVisiblePage
								deskRow(func() {
									quietButton(fmt.Sprintf("%s (%d)", tr("Load more"), len(visible)-len(shown))).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.pageAction(func() {
										d.visibleLimit = next
									}))
								})
							}
						})
					})
				})
			}
			if !narrow || d.detail {
				cardSurface(14).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.ScrollView().Style(s.Grow(1)).Children(func() {
						ui.Column().Style(s.Padding(18), s.Gap(12)).Children(func() {
							if d.history {
								a.deskResult(d.results[d.output])
								return
							}
							a.editorialDetail(d.topics[visible[d.selected]])
						})
					})
					if !d.history {
						a.writingBar(d.topics[visible[d.selected]])
					}
				})
			}
		})
	})
}

func deriveWorkspaceName(goal string) string {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return tr("My workspace")
	}
	runes := []rune(goal)
	if len(runes) > 18 {
		return string(runes[:18]) + "…"
	}
	return goal
}

func (a *App) startOnboardingWorkspace() {
	d := &a.desk
	if d.busy {
		return
	}
	goal := strings.TrimSpace(d.onboardGoal)
	if goal == "" {
		a.notifyErr(tr("Tell us your domain first (e.g. AI tools and coding)."))
		return
	}
	plat := orDefault(strings.TrimSpace(d.onboardPlatform), "X")
	if plat != "X" && plat != "小红书" && plat != "公众号" {
		plat = "X"
	}
	w := newEditorialDesk()
	w.Name = deriveWorkspaceName(goal)
	w.Goal = goal
	w.Brief.Audience = strings.TrimSpace(d.onboardAudience)
	w.Brief.Platform = plat
	a.saveDesk(w)
}

func (a *App) deskWelcome() {
	d := &a.desk
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(16), s.Padding(12, 0, 24, 0), s.MaxWidth(640)).Children(func() {
			if d.err != "" {
				cardSurface(12).Style(s.Padding(14), s.Gap(8)).Children(func() {
					hint(d.err)
					deskRow(func() {
						quietButton(tr("Refresh")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { a.loadDesk(0) }))
					})
				})
			}
			cardSurface(16).Style(s.Padding(24), s.Gap(14)).Children(func() {
				ui.Text(tr("Welcome to Creator Workspace")).Style(s.FontSize(20), s.FontWeight(700))
				hint(tr("Tell Grabby three things. We'll pick sensible defaults for sources, scoring, and today's picks — you can fine-tune everything later."))
				ui.Field(tr("Your domain / niche"), func() {
					textInput(&d.onboardGoal).Placeholder(tr("e.g. AI tools and developer productivity"))
				})
				ui.Field(tr("Audience"), func() {
					textInput(&d.onboardAudience).Placeholder(tr("e.g. Developers and indie makers"))
				})
				plat := orDefault(d.onboardPlatform, "X")
				ui.Field(tr("Primary platform"), func() {
					selectInput(&plat, []string{"X", "小红书", "公众号"}).Style(s.MaxWidth(200)).OnChange(a.action(func() {
						d.onboardPlatform = plat
					}))
				})
				deskRow(func() {
					primaryButton(tr("Start discovering"), d.busy).OnClick(a.action(a.startOnboardingWorkspace))
					quietButton(tr("More settings")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
						d.draft = newEditorialDesk()
						d.draft.Goal = strings.TrimSpace(d.onboardGoal)
						d.draft.Brief.Audience = strings.TrimSpace(d.onboardAudience)
						d.draft.Brief.Platform = orDefault(d.onboardPlatform, "X")
						if d.draft.Goal != "" {
							d.draft.Name = deriveWorkspaceName(d.draft.Goal)
						}
						d.scopeAdvanced = false
						d.editing = true
					}))
				})
				metaLabel(tr("Existing subscriptions are reused automatically. Add or adjust sources later in Setup."))
			})
		})
	})
}

func (a *App) clusterStatusBanner() {
	d := &a.desk
	if d.active.Archived || d.setupTab != "" || d.count == 0 || d.clusteredCount >= d.count || d.clustering {
		return
	}
	remaining := d.count - d.clusteredCount
	ui.Row().Style(s.Padding(6, 10), s.Radius(8), s.Background(bgSubtle()), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
		ui.Text(tr("AI grouping: %d/%d items grouped · %d remaining — similar stories may look split", d.clusteredCount, d.count, remaining)).Style(s.FontSize(11.5), s.TextColor(textSoft()), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
		quietButtonDisabled(tr("Continue grouping"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11), s.Padding(2, 7)).Tooltip(tr("Batches of up to 60 items, about 20-40 seconds each, one model call per batch. You can stop and continue later.")).OnClick(a.action(a.clusterDesk))
		quietButton(tr("Details")).Style(s.FontSize(11), s.Padding(2, 7)).OnClick(a.action(func() { d.navigate("ops") }))
	})
}

func (a *App) deskEmptyChecklist() {
	d := &a.desk
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		cardSurface(16).Style(s.Padding(22), s.Gap(14), s.MaxWidth(680)).Children(func() {
			ui.Text(tr("Get your workspace ready in 3 steps")).Style(s.FontSize(17), s.FontWeight(700))
			hint(tr("No topics collected yet. Follow these steps to start discovering high-potential topics."))

			stepRow := func(num, title, desc string, done bool, actionFn func()) {
				ui.Row().Style(s.Padding(12, 14), s.Radius(10), s.Background(bgSubtle()), s.Gap(12), s.Align(s.Center)).Children(func() {
					badgeBg := s.Palette.Accent.Alpha(0.12)
					badgeFg := s.Palette.Accent
					badgeText := num
					if done {
						badgeBg = s.Palette.Success.Alpha(0.16)
						badgeFg = s.Palette.Success
						badgeText = "✓"
					}
					ui.Box().Style(s.Width(26), s.Height(26), s.Radius(13), s.Background(badgeBg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						ui.Text(badgeText).Style(s.FontSize(12), s.FontWeight(700), s.TextColor(badgeFg))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(650))
						metaLabel(desc)
					})
					if actionFn != nil {
						actionFn()
					}
				})
			}

			hasSources := len(d.sources) > 0
			srcDesc := tr("Bind existing subscription groups or add YouTube / TikTok / Reddit / X sources.")
			if hasSources {
				srcDesc = tr("%d sources bound to this workspace.", len(d.sources))
			}
			stepRow("1", tr("Bind data sources"), srcDesc, hasSources, func() {
				quietButton(tr("Manage sources")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { d.navigate("sources") }))
			})

			stepRow("2", tr("Collect latest content"), tr("Fetch recent posts from bound sources and automatically rank them into topics."), d.count > 0, func() {
				primaryButton(tr("Collect now"), d.taskBusy()).OnClick(a.action(a.collectDesk))
			})

			stepRow("3", tr("Discover & draft"), tr("Pick from Today’s top 5 topics, generate angles with AI, and draft in your voice."), false, nil)
		})
	})
}

func (a *App) emptyBenchmarkCard() {
	d := &a.desk
	cardSurface(14).Style(s.Padding(20), s.Gap(10), s.MaxWidth(620)).Children(func() {
		deskTitle(tr("Track benchmark creators"))
		hint(tr("Add benchmark accounts in Scope & goals to see their weekly coverage."))
		deskRow(func() {
			primaryButton(tr("Add benchmark accounts"), false).OnClick(a.action(func() {
				d.prepareDraftConfig()
				d.scopeAdvanced = true
				d.navigate("config")
			}))
		})
	})
}

func (a *App) deskEntry(i int, title, meta string, selected bool) {
	d := &a.desk
	b := ui.ButtonBase().Style(s.Radius(10), s.Padding(12), s.Hover(s.Background(s.Palette.SurfaceHover)))
	if selected {
		b.Style(s.Background(s.Palette.Accent.Alpha(.12)))
	}
	b.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
			ui.Text(fmt.Sprintf("%02d", i+1)).Style(s.FontSize(12), s.TextColor(s.Palette.Accent), s.FontWeight(650))
			ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(5)).Children(func() {
				ui.Text(title).Style(s.MaxLines(2), s.FontSize(14), s.FontWeight(600))
				hint(meta)
			})
		})
	}).OnClick(a.action(func() {
		if d.history {
			d.output = i
		} else {
			d.selected = i
		}
		d.detail = true
	}))
}

func (a *App) deskEditor() {
	d := &a.desk
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(0, 0, 24, 0), s.MaxWidth(740)).Children(func() {
			// Card 1: Creator Positioning (Required basics)
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(10)).Children(func() {
				deskRow(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						if d.draft.ID == 0 {
							deskTitle(tr("1. Creator positioning (New workspace)"))
						} else {
							deskTitle(tr("1. Creator positioning"))
						}
						hint(tr("Define your niche and audience so AI prioritizes topics that fit your channel."))
					})
				})
				a.editorialPreset()
				ui.Field(tr("Workspace name"), func() { textInput(&d.draft.Name).Placeholder(tr("e.g. Weekly creator picks")) })
				ui.Field(tr("Audience and goal"), func() { textInput(&d.draft.Goal).Placeholder(tr("e.g. Practical tutorials for developers")) })
				ui.Field(tr("Audience"), func() { textInput(&d.draft.Brief.Audience).Placeholder(tr("e.g. Developers and indie makers")) })
				editorPlatform := orDefault(d.draft.Brief.Platform, "X")
				ui.Field(tr("Primary platform"), func() {
					selectInput(&editorPlatform, []string{"X", "小红书", "公众号"}).Style(s.MaxWidth(200)).OnChange(a.action(func() {
						d.draft.Brief.Platform = editorPlatform
					}))
				})
				a.editorialTargetsRow()
			})

			// Card 2: Information Scope
			a.editorialScopeCard()

			// Card 3: Scoring focus
			a.editorialScoringCard()

			// Card 4: Writing Style & Schedule (Optional)
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(10)).Children(func() {
				deskTitle(tr("4. Writing voice & automation"))
				collapsibleInput(tr("Writing preferences and samples"), &d.advanced, func() {
					a.styleSamples()
					ui.Field(tr("Target readers"), func() { textInput(&d.draft.Brief.Audience) })
					ui.Field(tr("Writing style"), func() { textInput(&d.draft.Brief.Style) })
					ui.Field(tr("Phrases to avoid"), func() { textInput(&d.draft.Brief.Avoid) })
				})
				dailyOn := strings.TrimSpace(d.draft.DailyAt) != ""
				deskRow(func() {
					checkboxInput(&dailyOn, tr("Daily refresh · local time")).OnChange(a.action(func() {
						if dailyOn {
							if strings.TrimSpace(d.draft.DailyAt) == "" {
								d.draft.DailyAt = "08:30"
							}
						} else {
							d.draft.DailyAt = ""
						}
					}))
					if dailyOn {
						parsed, err := time.Parse("15:04", strings.TrimSpace(d.draft.DailyAt))
						if err != nil {
							parsed = time.Date(2026, 1, 1, 8, 30, 0, 0, time.Local)
						}
						tm := ui.NewSignal(time.Date(2026, 1, 1, parsed.Hour(), parsed.Minute(), 0, 0, time.Local))
						ui.Watch(tm.Get, func(_, next time.Time) {
							d.draft.DailyAt = next.Format("15:04")
						})
						ui.TimeInput(tm)
					}
				})
				hint(tr("Runs while Grabby is open. Updates rankings locally without calling AI."))
				if d.draft.ID != 0 {
					checkboxInput(&d.draft.Archived, tr("Archive workspace (retain drafts)"))
				}
			})

			// Save / Cancel action row
			deskRow(func() {
				primaryButton(tr("Save"), d.busy).OnClick(a.action(func() { a.saveDesk(d.draft) }))
				if d.editing {
					quietButton(tr("Cancel")).OnClick(a.action(func() { d.editing = false }))
				}
			})
		})
	})
}

func (a *App) deskReference(it Item) {
	ui.ButtonBase().Style(s.Padding(6), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
		ui.Text(it.DisplaySource()+"  ↗  "+orDefault(it.Title, it.URL)).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(s.Palette.Accent), s.MaxLines(3))
	}).OnClick(a.action(func() { a.openReader(it) }))
}

func (a *App) deskResult(r curation.Result) {
	deskTitle(r.Title)
	deskRow(func() {
		meta := r.Created.Local().Format("2006-01-02 15:04")
		if r.Model != "" {
			meta += " · " + r.Model
		}
		if fmtLabel := map[string]string{"article": tr("Full article"), "ideas": tr("Ideas"), "post": tr("Short post"), "outline": tr("Outline"), "script": tr("Video script"), "needs": tr("Comment insights"), "chat": tr("Discuss")}[r.Format]; fmtLabel != "" {
			meta += " · " + fmtLabel
		}
		ui.Text(meta).Style(s.FontSize(12), s.TextColor(textSoft()), s.Grow(1), s.MaxLines(1))
		quietButton(tr("Copy with sources")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(12)).OnClick(a.action(func() {
			var b strings.Builder
			fmt.Fprintf(&b, "%s\n\n%s\n", r.Title, r.Draft)
			if len(r.Evidence) > 0 {
				b.WriteString("\n参考来源：")
				for _, e := range r.Evidence {
					fmt.Fprintf(&b, "\n- %s %s", e.Title, e.URL)
				}
			}
			a.copyText(b.String())
		}))
		if len(r.Pitches) == 0 && r.IsDraft() && !a.desk.active.Archived && r.Link == "" {
			label := tr("Move to trash")
			if r.Trashed {
				label = tr("Restore draft")
			}
			quietButton(label).Style(s.FontSize(12)).Disabled(a.desk.managing || a.desk.savingDrafts()).OnClick(a.action(func() { a.manageDraft(&r) }))
		}
	})
	if r.Question != "" {
		hint(r.Question)
	}
	if r.Reason != "" {
		ui.Column().Style(s.Padding(10, 12), s.Radius(8), s.Background(bgSubtle()), s.Gap(4)).Children(func() {
			deskRow(func() {
				if r.Format == "chat" || r.Format == "needs" {
					accentChip(tr("Evidence"))
				} else {
					accentChip(tr("Why this topic"))
				}
			})
			hint(r.Reason)
		})
	}
	if len(r.Checks) > 0 && r.IsDraft() {
		ui.Column().Style(s.Padding(10, 12), s.Radius(8), s.Background(warm()), s.Gap(4)).Children(func() {
			deskRow(func() {
				accentChip(tr("Checks before posting"))
			})
			for _, chk := range r.Checks {
				ui.Text("• "+chk).Style(s.FontSize(12), s.TextColor(textSoft()), s.LineHeight(1.4))
			}
		})
	}
	if len(r.Pitches) > 0 {
		for _, p := range r.Pitches {
			p := p
			ui.Column().Style(s.Padding(12), s.Radius(10), s.Background(bgSubtle()), s.Gap(6)).Children(func() {
				deskTitle(p.Title)
				hint(p.Reason)
				if !a.desk.active.Archived {
					deskRow(func() {
						quietButton(tr("Open topic")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { a.openPitch(p) }))
					})
				}
			})
		}
	} else {
		if r.IsDraft() && !r.Trashed && !a.desk.active.Archived {
			if !a.desk.managing {
				a.draftEditor(&a.desk.results[a.desk.output])
			} else {
				ui.Spinner()
			}
		} else {
			markdown.View(r.Draft, nil)
		}
	}
	if len(r.Evidence) > 0 {
		deskTitle(tr("Source material"))
		var mediaURLs []string
		for _, e := range r.Evidence {
			a.deskReference(Item{ID: e.ID, Title: e.Title, URL: e.URL, OriginSource: e.Source})
			for _, u := range e.Media {
				if len(mediaURLs) < 6 {
					mediaURLs = append(mediaURLs, u)
				}
			}
		}
		if len(mediaURLs) > 0 && r.IsDraft() {
			ui.Column().Style(s.Padding(10, 12), s.Radius(8), s.Background(bgSubtle()), s.Gap(6)).Children(func() {
				metaLabel(tr("Source images (%d) · click to copy URL", len(mediaURLs)))
				ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
					for i, u := range mediaURLs {
						u := u
						idx := i + 1
						quietButton(tr("Image %d", idx)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11.5)).Tooltip(u).OnClick(a.action(func() {
							a.copyText(u)
							a.notify(tr("Image URL copied"))
						}))
					}
				})
			})
		}
	}
}
