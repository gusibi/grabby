package nativeui

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"go-server/internal/application/workspace"
	"go-server/internal/domain/curation"
)

func isPluginSourceType(t string) bool {
	return t != "" && t != "rss" && t != "web_scrape" && t != "api"
}

func sourceErrorLabel(kind string) string {
	switch kind {
	case "auth":
		return tr("Sign-in or API key expired — reconnect this source")
	case "permission":
		return tr("Access denied — check this source's permissions")
	case "not_found":
		return tr("Address not found (404) — check the source URL")
	case "rate_limit":
		return tr("Rate limited (429) — wait a few minutes and retry")
	case "timeout":
		return tr("Request timed out — the source is slow or unreachable")
	case "network":
		return tr("Network or DNS problem — check your connection")
	case "parse":
		return tr("Response could not be parsed — the source format may have changed")
	case "source_down":
		return tr("Source server is temporarily down (5xx) — retry later")
	case "http":
		return tr("Source returned an HTTP error — retry or check its URL")
	default:
		return tr("Fetch failed — retry or check source settings")
	}
}

func sourceErrorShort(kind string) string {
	switch kind {
	case "auth":
		return tr("sign-in expired")
	case "permission":
		return tr("access denied")
	case "not_found":
		return tr("URL not found")
	case "rate_limit":
		return tr("rate limited")
	case "timeout":
		return tr("timed out")
	case "network":
		return tr("network error")
	case "parse":
		return tr("parse error")
	case "source_down":
		return tr("source down")
	case "http":
		return tr("HTTP error")
	default:
		return tr("fetch failed")
	}
}

func (d *workspaceState) pluginSuggestedSources() []curation.WorkspaceSourceStatus {
	var out []curation.WorkspaceSourceStatus
	for _, st := range d.suggestedSources {
		if isPluginSourceType(st.Type) {
			out = append(out, st)
		}
	}
	return out
}

func (d *workspaceState) pluginSuggestedCount() int {
	return len(d.pluginSuggestedSources())
}

func (a *App) openQuickAddMonid() {
	d := &a.desk
	a.ensurePluginsLoaded()
	d.quickMode = orDefault(d.quickMode, "youtube")
	d.quickSchedule = orDefault(d.quickSchedule, "0 * * * *")
	d.quickPaid = false
	d.quickCost = ""
	d.quickKey = ""
	d.addingSource = true
}

func (a *App) deskSourcesPage() {
	d := &a.desk
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(0, 0, 18, 0), s.MaxWidth(820)).Children(func() {
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(10)).Children(func() {
				deskRow(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						deskTitle(tr("Workspace data sources · %d bound", len(d.sources)))
						hint(tr("Sources bound here are collected together and ranked into daily topics."))
					})
					quietButton(tr("+ Add Monid source")).OnClick(a.action(a.openQuickAddMonid))
					primaryButton(tr("Collect now"), d.taskBusy()).OnClick(a.action(a.collectDesk))
				})

				if len(d.suggestedSources) > 0 {
					ui.Column().Style(s.Gap(6), s.Padding(10, 12), s.Radius(10), s.Background(warm())).Children(func() {
						ui.Text(tr("Available sources not yet in this workspace")).Style(s.FontSize(12), s.FontWeight(650), s.TextColor(orange()))
						for _, src := range d.suggestedSources {
							st := src
							deskRow(func() {
								ui.Text(st.Name).Style(s.FontSize(12.5), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
								if st.Category != "" {
									softChip(categoryDisplay(st.Category))
								}
								metaLabel(tr("%d items (7d)", st.RecentItems))
								quietButton(tr("+ Add")).Style(s.FontSize(11.5)).OnClick(a.action(func() {
									a.addSourceToDesk(st.ID)
								}))
							})
						}
					})
				}

				if len(d.sources) == 0 {
					ui.Column().Style(s.Padding(14), s.Radius(10), s.Background(bgSubtle()), s.Gap(8)).Children(func() {
						ui.Text(tr("No sources bound yet")).Style(s.FontSize(13.5), s.FontWeight(650))
						hint(tr("Bind subscription groups in Scope & goals, or add a Monid platform source (YouTube, TikTok, Reddit, X, RedNote, Douyin)."))
						deskRow(func() {
							quietButton(tr("Go to Scope & goals")).OnClick(a.action(func() {
								d.prepareDraftConfig()
								d.navigate("config")
							}))
							quietButton(tr("+ Add Monid source")).OnClick(a.action(a.openQuickAddMonid))
						})
					})
					return
				}

				if d.sourceSort == nil {
					d.sourceSort = ui.NewSignal(ui.SortOrder{Column: "recent", Descending: true})
				}
				rows := slices.Clone(d.sources)
				order := d.sourceSort.Get()
				sort.SliceStable(rows, func(i, j int) bool {
					a, b := rows[i], rows[j]
					var less bool
					switch order.Column {
					case "name":
						less = strings.ToLower(a.Name) < strings.ToLower(b.Name)
					case "type":
						less = a.Type < b.Type
					case "fetched":
						var ta, tb int64
						if a.LastFetchedAt != nil {
							ta = a.LastFetchedAt.Unix()
						}
						if b.LastFetchedAt != nil {
							tb = b.LastFetchedAt.Unix()
						}
						less = ta < tb
					default:
						less = a.RecentItems < b.RecentItems
					}
					if order.Descending {
						return !less
					}
					return less
				})
				cols := []ui.TableColumn{
					{ID: "name", Title: tr("Source"), Sortable: true, MinWidth: 140},
					{ID: "type", Title: tr("Type"), Width: 76, Sortable: true},
					{ID: "recent", Title: tr("7d items"), Width: 72, Align: s.End, Sortable: true},
					{ID: "fetched", Title: tr("Status & last success"), Width: 220, Sortable: true},
					{ID: "action", Title: "", Width: 136, Align: s.End, Fixed: true},
				}
				tableH := float32(min(len(rows), 10)*46 + 38)
				ui.Table(rows, func(st curation.WorkspaceSourceStatus) string { return st.ID }, cols, func(st curation.WorkspaceSourceStatus, col int) {
					switch col {
					case 0:
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(st.Name).Style(s.FontSize(12.5), s.FontWeight(600), s.MaxLines(1), s.Grow(1), s.MinWidth(0))
							if st.Category != "" {
								softChip(categoryDisplay(st.Category))
							}
						})
					case 1:
						softChip(st.Type)
					case 2:
						ui.Text(fmt.Sprint(st.RecentItems)).Style(s.FontSize(12.5), s.TextColor(textSoft()))
					case 3:
						if st.LastError != "" {
							ui.Column().Style(s.Gap(1), s.MinWidth(0)).Children(func() {
								ui.Text(sourceErrorLabel(st.ErrorKind)).Tooltip(st.LastError).Style(s.FontSize(11), s.FontWeight(550), s.TextColor(s.Palette.Danger), s.MaxLines(1), s.Grow(1), s.MinWidth(0))
								if st.LastSuccessAt != nil && !st.LastSuccessAt.IsZero() {
									metaLabel(tr("Last success %s", timeAgo(*st.LastSuccessAt)))
								} else {
									metaLabel(tr("No successful fetch yet"))
								}
							})
						} else if st.LastFetchedAt != nil && !st.LastFetchedAt.IsZero() {
							ui.Column().Style(s.Gap(1), s.MinWidth(0)).Children(func() {
								metaLabel(tr("OK · %s", timeAgo(*st.LastFetchedAt)))
								if st.LastSuccessAt != nil && !st.LastSuccessAt.IsZero() && st.LastSuccessAt.Before(*st.LastFetchedAt) {
									metaLabel(tr("Last success %s", timeAgo(*st.LastSuccessAt)))
								}
							})
						} else {
							metaLabel(tr("Never fetched"))
						}
					case 4:
						ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Justify(s.End)).Children(func() {
							if st.Enabled {
								label := tr("Fetch")
								if st.LastError != "" {
									label = tr("Retry")
								}
								quietButtonDisabled(label, d.taskBusy()).Style(s.FontSize(11), s.Padding(2, 6)).OnClick(a.action(func() {
									a.retryDeskSource(st.ID, st.Name)
								}))
							}
							if st.Direct {
								quietButton(tr("Remove")).Style(s.FontSize(11), s.Padding(2, 6)).OnClick(a.action(func() {
									w := d.active
									w.Brief.Groups = append([]string(nil), w.Brief.Groups...)
									w.Brief.SourceIDs = slices.Clone(w.Brief.SourceIDs)
									if idx := slices.Index(w.Brief.SourceIDs, st.ID); idx >= 0 {
										w.Brief.SourceIDs = slices.Delete(w.Brief.SourceIDs, idx, idx+1)
										a.saveDesk(w)
									}
								}))
							}
						})
					}
				}).Sort(d.sourceSort).RowHeight(46).Style(s.Height(tableH))
			})
		})
	})
}

func (a *App) deskOpsPage() {
	d := &a.desk
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(0, 0, 18, 0), s.MaxWidth(820)).Children(func() {
			// Maintenance & AI Clustering Card
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(10)).Children(func() {
				deskRow(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						deskTitle(tr("Topic pipeline & maintenance"))
						meta := tr("Semantic cache: %d / %d items", d.clusteredCount, d.count)
						if d.count > d.clusteredCount {
							meta += " · " + tr("%d ungrouped · 1 model call per batch of 60 (~20-40s)", d.count-d.clusteredCount)
						}
						metaLabel(meta)
					})
				})
				deskRow(func() {
					clusterLabel := tr("AI cluster")
					if d.count > 0 {
						if d.clusteredCount >= d.count {
							clusterLabel = tr("Clustered ✓ (%d/%d)", d.clusteredCount, d.count)
						} else {
							clusterLabel = tr("AI cluster (%d/%d)", d.clusteredCount, d.count)
						}
					}
					quietButtonDisabled(clusterLabel, d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(a.clusterDesk))
					iconTextButton(iconRefresh, tr("Refresh ranking")).Disabled(d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { a.openDesk(d.active.ID, true) }))
				})
				hint(tr("AI cluster merges similar stories across different platforms in batches of up to 60 (about 20-40 seconds per batch, one model call each). You can stop and continue later; Refresh ranking recalculates local scores without calling AI."))
			})

			// Execution Logs Card
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(8)).Children(func() {
				deskTitle(tr("Execution log & cache status"))
				if d.activity.Active != nil {
					a.renderTaskRecord(*d.activity.Active, true)
				}
				if len(d.activity.History) == 0 && d.activity.Active == nil {
					hint(tr("No workspace operations recorded in this session yet."))
				}
				for i, rec := range d.activity.History {
					if i >= 6 {
						break
					}
					a.renderTaskRecord(rec, i == 0 && d.activity.Active == nil)
				}
			})

			// Snapshot Run History Card
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(8)).Children(func() {
				schedule := d.active.DailyAt
				if schedule == "" {
					schedule = tr("Off")
				}
				deskTitle(tr("Run history"))
				hint(tr("Daily refresh %s · 30 snapshots. Manual changes saved only when schedules are off.", schedule))
				if len(d.runs) == 0 {
					hint(tr("No snapshots recorded yet."))
				}
				for i, r := range d.runs[:min(12, len(d.runs))] {
					ui.Column().Style(s.Padding(10, 12), s.Radius(10), s.Background(bgSubtle()), s.Gap(4)).Children(func() {
						label := tr("Manual snapshot")
						if r.Trigger == "view" {
							label = tr("Live preview")
						} else if r.Trigger == "scheduled" {
							label = tr("Scheduled snapshot")
						}
						deskRow(func() {
							ui.Text(r.At.Local().Format("2006-01-02 15:04:05")+" · "+label).Style(s.FontSize(13), s.FontWeight(650), s.Grow(1))
							metaLabel(tr("%d items · %d topics", r.Count, r.TopicTotal()))
						})
						if i+1 < len(d.runs) {
							old := d.runs[i+1]
							metaLabel(tr("Items %+d · Topics %+d", r.Count-old.Count, r.TopicTotal()-old.TopicTotal()))
						}
						var titles []string
						for _, g := range r.Groups[:min(3, len(r.Groups))] {
							titles = append(titles, g.Title)
						}
						if len(titles) > 0 {
							ui.Text(strings.Join(titles, "   /   ")).Style(s.MaxLines(2), s.FontSize(12), s.TextColor(textSoft()))
						}
					})
				}
			})
		})
	})
}

func (a *App) renderTaskRecord(rec workspace.TaskRecord, expandLogs bool) {
	bg := bgSubtle()
	if rec.Running {
		bg = warm()
	}
	ui.Column().Style(s.Padding(8, 10), s.Radius(8), s.Background(bg), s.Gap(4)).Children(func() {
		deskRow(func() {
			if rec.Running {
				ui.Spinner()
			}
			status := tr("Done")
			if rec.Running {
				status = tr("Running")
			} else if rec.Error != "" {
				status = tr("Failed")
			}
			ui.Text(fmt.Sprintf("%s · %s", rec.Title, status)).Style(s.FontSize(12.5), s.FontWeight(650), s.Grow(1), s.MaxLines(1))
			metaLabel(fmt.Sprintf("%s · %ds", rec.StartedAt.Local().Format("15:04:05"), rec.ElapsedSec))
		})
		if rec.Error != "" {
			ui.Text(rec.Error).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.MaxLines(2))
		} else if rec.Summary != "" {
			deskRow(func() {
				ui.Text(rec.Summary).Style(s.FontSize(12), s.TextColor(textSoft()), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
				if rec.Kind == "collect" && !rec.Running {
					quietButton(tr("Why not selected?")).Style(s.FontSize(11.5), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(a.openSelectionAudit))
				}
			})
		} else if rec.Step != "" {
			ui.Text(rec.Step).Style(s.FontSize(12), s.TextColor(orange()), s.MaxLines(2))
		}
		if expandLogs && len(rec.Logs) > 0 {
			start := max(0, len(rec.Logs)-8)
			for _, step := range rec.Logs[start:] {
				col := textSoft()
				if step.Level == "error" {
					col = s.Palette.Danger
				} else if step.Level == "ok" {
					col = orange()
				}
				ui.Text(fmt.Sprintf("%s  %s", step.At.Local().Format("15:04:05"), step.Message)).Style(s.FontSize(11.5), s.Font("monospace"), s.TextColor(col), s.MaxLines(2))
			}
		}
	})
}

func (a *App) hasMonidSharedKey() bool {
	for _, p := range a.plugins {
		if p.Type == "monid" {
			if st, ok := p.Secrets["api_key"]; ok && st.Set {
				return true
			}
		}
	}
	return false
}

func (a *App) quickAddSourceModal() {
	d := &a.desk
	a.modal(&d.addingSource, func() {
		ui.Column().Style(s.MinWidth(440), s.MaxWidth(520), s.Padding(8), s.Gap(10)).Children(func() {
			deskTitle(tr("Add Monid collection source"))
			hint(tr("Creates a Monid subscription and binds it directly to this workspace."))

			modes := []struct{ value, label string }{
				{"youtube", tr("YouTube · Keyword (Free)")},
				{"channel", tr("YouTube · Channel (Free)")},
				{"tiktok", tr("TikTok · Keyword (Free)")},
				{"reddit", tr("Reddit · Keyword (Free)")},
				{"community", tr("Reddit · Subreddit (Free)")},
				{"x", tr("X · Account (Paid)")},
				{"rednote", tr("RedNote · Keyword (Paid)")},
				{"douyin", tr("Douyin · Keyword (Paid)")},
			}
			labels := make([]string, len(modes))
			cur := modes[0].label
			for i, m := range modes {
				labels[i] = m.label
				if m.value == d.quickMode {
					cur = m.label
				}
			}
			ui.Field(tr("Platform & mode"), func() {
				selectInput(&cur, labels).OnChange(a.action(func() {
					for _, m := range modes {
						if m.label == cur {
							d.quickPaid = false
							d.quickCost = ""
							d.quickMode = m.value
							break
						}
					}
				}))
			})
			ui.Field(tr("Keyword / channel / account"), func() {
				textInput(&d.quickQuery).Placeholder(tr("e.g. AI tools, @channel, r/aivideo"))
			})
			ui.Field(tr("Display name (optional)"), func() {
				textInput(&d.quickName).Placeholder(tr("Auto-generated if left blank"))
			})
			schedules := []struct{ value, label string }{
				{"0 * * * *", tr("Every hour (best for growth tracking)")},
				{"0 */6 * * *", tr("Every 6 hours")},
				{"0 8 * * *", tr("Daily at 08:00")},
			}
			schedLabels := make([]string, len(schedules))
			curSched := schedules[0].label
			for i, sc := range schedules {
				schedLabels[i] = sc.label
				if sc.value == d.quickSchedule {
					curSched = sc.label
				}
			}
			ui.Field(tr("Collection frequency"), func() {
				selectInput(&curSched, schedLabels).OnChange(a.action(func() {
					for _, sc := range schedules {
						if sc.label == curSched {
							d.quickPaid = false
							d.quickSchedule = sc.value
							break
						}
					}
				}))
			})
			if paidMode(d.quickMode) {
				ui.Field(tr("Estimated limit per run (USD)"), func() { textInput(&d.quickCost).Placeholder("0.01").OnChange(a.action(func() { d.quickPaid = false })) })
				checkboxInput(&d.quickPaid, tr("Allow paid manual and scheduled runs at the selected interval"))
			}
			if a.hasMonidSharedKey() {
				deskRow(func() {
					accentChip(tr("Using shared Monid API Key from Plugin Settings"))
				})
			} else {
				ui.Field(tr("Shared Monid API Key (saved once for all Monid sources)"), func() {
					textInput(&d.quickKey).Password(true).Placeholder(tr("Enter Monid API Key"))
				})
			}
			deskRow(func() {
				ui.Spacer().Style(s.Grow(1))
				quietButton(tr("Cancel")).OnClick(a.action(func() { d.addingSource = false }))
				primaryButton(tr("Add to workspace"), false).OnClick(a.action(a.createQuickMonidSource))
			})
		})
	})
}
