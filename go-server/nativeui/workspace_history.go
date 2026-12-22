package nativeui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-server/internal/application/scheduler"
	"go-server/internal/domain/curation"
)

// freshnessStrip renders a single, unambiguous status line right under the
// top workspace action bar showing when sources were last checked, how many
// new items arrived today, and the real total vs ranked candidate count.
func (a *App) freshnessStrip() {
	d := &a.desk
	if d.active.Archived {
		return
	}
	f := d.freshness
	parts := []string{}
	if f != nil {
		if f.LastCheckedAt != nil && !f.LastCheckedAt.IsZero() {
			parts = append(parts, tr("Last checked %s", f.LastCheckedAt.Local().Format("15:04")))
		} else {
			parts = append(parts, tr("Sources not checked yet"))
		}
		if f.TodayAdded > 0 {
			if f.LastAddedAt != nil && !f.LastAddedAt.IsZero() {
				parts = append(parts, tr("Today +%d (latest %s)", f.TodayAdded, f.LastAddedAt.Local().Format("15:04")))
			} else {
				parts = append(parts, tr("Today +%d", f.TodayAdded))
			}
		} else if f.LastAddedAt != nil && !f.LastAddedAt.IsZero() {
			parts = append(parts, tr("Today +0 (latest %s)", f.LastAddedAt.Local().Format("01-02 15:04")))
		} else {
			parts = append(parts, tr("No items yet"))
		}
		if f.HasMore && f.RawItemCount > 0 {
			parts = append(parts, tr("Latest %d+ items · %d topics", f.RawItemCount, len(d.topics)))
		} else {
			parts = append(parts, tr("%d items · %d topics", f.RawItemCount, len(d.topics)))
		}
	} else if !d.updated.IsZero() {
		parts = append(parts, tr("%d items · %d topics · %s", d.count, len(d.topics), d.updated.Format("15:04")))
	}
	if d.syncing {
		parts = append(parts, tr("Catching up in background…"))
	}
	if len(parts) > 0 {
		metaLabel(strings.Join(parts, " · "))
	}
}

func (a *App) workspaceAlertsBanner() {
	d := &a.desk
	if d.active.Archived {
		return
	}

	hasFailed := d.freshness != nil && len(d.freshness.FailedSources) > 0
	noEnabled := d.freshness != nil && d.freshness.EnabledSources == 0 && len(d.sources) > 0
	dailyOff := d.active.DailyAt == ""
	if !hasFailed && !noEnabled && !dailyOff {
		return
	}
	// Keep alerts on a single compact strip so Today's Picks stays above the fold.
	bg := bgSubtle()
	fg := textSoft()
	if hasFailed || noEnabled {
		bg = warm()
		fg = orange()
	}
	ui.Row().Style(s.Padding(6, 10), s.Radius(8), s.Background(bg), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
		var msgs []string
		if noEnabled {
			msgs = append(msgs, tr("No enabled sources — updates paused"))
		} else if hasFailed {
			names := strings.Join(d.freshness.FailedSources[:min(2, len(d.freshness.FailedSources))], ", ")
			if len(d.freshness.FailedSources) > 2 {
				names += tr(" +%d more", len(d.freshness.FailedSources)-2)
			}
			if len(d.freshness.FailedSources) == 1 {
				for _, src := range d.sources {
					if src.Name == d.freshness.FailedSources[0] && src.ErrorKind != "" {
						names += " (" + sourceErrorShort(src.ErrorKind) + ")"
						break
					}
				}
			}
			msgs = append(msgs, tr("Failed: %s", names))
		}
		if dailyOff {
			msgs = append(msgs, tr("Daily board off"))
		}
		ui.Text(strings.Join(msgs, " · ")).Style(s.FontSize(11.5), s.TextColor(fg), s.FontWeight(550), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
		if dailyOff {
			quietButton(tr("Enable 08:30")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11), s.Padding(2, 7)).OnClick(a.action(func() {
				w := d.active
				w.DailyAt = "08:30"
				a.saveDesk(w)
			}))
		}
		if noEnabled {
			quietButton(tr("Enable sources")).Style(s.FontSize(11), s.Padding(2, 7)).OnClick(a.action(func() { d.navigate("sources") }))
		} else if hasFailed {
			quietButton(tr("Retry failed")).Disabled(d.taskBusy()).Style(s.FontSize(11), s.Padding(2, 7)).OnClick(a.action(a.retryFailedSources))
			quietButton(tr("Sources")).Style(s.FontSize(11), s.Padding(2, 7)).OnClick(a.action(func() { d.navigate("sources") }))
		}
	})
}

func (a *App) dailyDateSwitcher() {
	d := &a.desk
	now := time.Now()
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")

	ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
		pill(tr("Today"), d.historyDay == "").OnClick(a.action(func() {
			d.historyDay = ""
			d.selected = 0
		}))
		pill(tr("Yesterday"), d.historyDay == yesterday).OnClick(a.action(func() {
			d.historyDay = yesterday
		}))
		if len(d.dailyBoards) > 0 {
			options := []string{tr("Select date")}
			cur := options[0]
			for _, b := range d.dailyBoards {
				if b.Day == today {
					continue
				}
				label := tr("%s (%d picks)", b.Day, len(b.Picks))
				options = append(options, label)
				if b.Day == d.historyDay {
					cur = label
				}
			}
			if len(options) > 1 {
				selectInput(&cur, options).Style(s.Width(164)).OnChange(a.action(func() {
					if cur == options[0] {
						d.historyDay = ""
						return
					}
					for _, b := range d.dailyBoards {
						if tr("%s (%d picks)", b.Day, len(b.Picks)) == cur {
							d.historyDay = b.Day
							return
						}
					}
				}))
			}
		}
	})
}

func (a *App) persistentTodosSection() {
	d := &a.desk
	todos := curation.UnwrittenPersistentTodos(d.persistentTopics)
	if len(todos) == 0 {
		return
	}
	cardSurface(12).Style(s.Padding(12, 14), s.Gap(8), s.BorderWidth(1), s.BorderColor(orange().Alpha(0.35))).Children(func() {
		deskRow(func() {
			ui.Text(tr("Multi-day trends · Unwritten (%d)", len(todos))).Style(s.FontSize(13), s.FontWeight(700), s.TextColor(orange()), s.Grow(1))
			metaLabel(tr("On daily picks for consecutive days without a draft"))
		})
		for _, pt := range todos[:min(5, len(todos))] {
			pt := pt
			ui.Row().Style(s.Padding(8, 10), s.Radius(8), s.Background(bgSubtle()), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(pt.Title).Style(s.FontSize(13), s.FontWeight(650), s.MaxLines(2))
					traj := tr("%d consecutive days · Rank %s", pt.StreakDays, curation.FormatTrajectory(pt.Trajectory))
					if pt.Provisional {
						traj += " · " + tr("Provisional today")
					}
					metaLabel(traj)
				})
				quietButton(tr("Start writing")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11.5)).Tooltip(tr("Create a linked draft for this multi-day topic and open the editor.")).OnClick(a.action(func() {
					a.createManualTopicDraft(pt.Title, pt.TopicID, "", pt.Evidence)
				}))
				if len(pt.ItemIDs) > 0 {
					quietButton(tr("Ignore")).Disabled(d.marking).Style(s.FontSize(11.5)).OnClick(a.action(func() {
						a.saveTopicChange(topicChange{ids: pt.ItemIDs, title: pt.Title, before: pt.Status, after: "ignored"}, false)
						a.openDesk(d.active.ID, false)
					}))
				}
			})
		}
	})
}

func (a *App) historicalDailyBoardView() {
	d := &a.desk
	var board *curation.DailyBoard
	for i := range d.dailyBoards {
		if d.dailyBoards[i].Day == d.historyDay {
			board = &d.dailyBoards[i]
			break
		}
	}
	if board == nil {
		cardSurface(14).Style(s.Padding(20), s.Gap(10), s.MaxWidth(640)).Children(func() {
			deskTitle(tr("%s · Not recorded", d.historyDay))
			hint(tr("No daily board was recorded on this date (daily refresh was off, not reached yet, or Grabby was closed). Today's data is never used to fabricate past boards."))
			deskRow(func() {
				quietButton(tr("Back to Today")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { d.historyDay = "" }))
			})
		})
		return
	}

	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(10), s.Padding(0, 0, 20, 0), s.MaxWidth(860)).Children(func() {
			// Board metadata header
			cardSurface(12).Style(s.Padding(12, 14), s.Gap(5)).Children(func() {
				compText := tr("Complete")
				if board.Completeness == "partial" {
					compText = tr("Partial")
				} else if board.Completeness == "empty" {
					compText = tr("Empty")
				}
				deskRow(func() {
					deskTitle(tr("%s Daily Picks (%d)", board.Day, len(board.Picks)))
					softChip(compText)
				})
				meta := tr("Generated %s · Scope: %s", board.GeneratedAt.Local().Format("2006-01-02 15:04"), orDefault(board.ScopeLabel, tr("All subscriptions")))
				if board.Scope != "" && board.Scope != d.active.Scope() {
					meta += " · " + tr("Scope changed — ranks not directly comparable")
				}
				metaLabel(meta)
				if board.MissingNote != "" {
					ui.Text(tr("Missing data: %s", board.MissingNote)).Style(s.FontSize(12), s.TextColor(orange()))
				}
			})

			if len(board.Picks) == 0 {
				emptyState(tr("No picks recorded on this date"), tr("No unwritten topics matched this workspace scope that day."))
				return
			}

			for _, pick := range board.Picks {
				pick := pick
				cardSurface(12).Style(s.Padding(14, 16), s.Gap(8)).Children(func() {
					deskRow(func() {
						ui.Text(fmt.Sprintf("#%d", pick.Rank)).Style(s.FontSize(16), s.FontWeight(700), s.TextColor(orange()))
						ui.Text(pick.Title).Style(s.FontSize(14.5), s.FontWeight(650), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
						metaLabel(tr("%d pts · %d sources", pick.Score, pick.Sources))
					})
					if pick.Reason != "" {
						hint(pick.Reason)
					}

					// Post-hoc follow-up evidence (Item 5)
					if fu := pick.FollowUp; fu != nil {
						var fuParts []string
						if fu.NextDayRank > 0 {
							fuParts = append(fuParts, tr("Next day #%d", fu.NextDayRank))
						} else if fu.NextDayRank == 0 {
							fuParts = append(fuParts, tr("Not on next-day board"))
						} else {
							fuParts = append(fuParts, tr("Next day not recorded"))
						}
						if fu.Day3Rank > 0 {
							fuParts = append(fuParts, tr("Day 3 #%d", fu.Day3Rank))
						}
						if fu.NewIndependentSources > 0 {
							fuParts = append(fuParts, tr("+%d new sources", fu.NewIndependentSources))
						}
						for _, c := range fu.Counters[:min(2, len(fu.Counters))] {
							switch c.SampleNote {
							case "growing":
								fuParts = append(fuParts, tr("%s %s +%s (sampled %s)", c.Platform, c.Metric, formatCount(c.Delta), c.SampledAt.Local().Format("01-02 15:04")))
							case "flat":
								fuParts = append(fuParts, tr("%s %s flat (sampled %s)", c.Platform, c.Metric, c.SampledAt.Local().Format("01-02 15:04")))
							default:
								fuParts = append(fuParts, tr("%s not sampled later", c.Platform))
							}
						}
						if fu.ScopeChanged {
							fuParts = append(fuParts, tr("Scope changed"))
						}
						ui.Column().Style(s.Padding(8, 10), s.Radius(8), s.Background(bgSubtle()), s.Gap(3)).Children(func() {
							ui.Text(tr("Follow-up: %s", strings.Join(fuParts, " · "))).Style(s.FontSize(12), s.TextColor(textSoft()))
						})
					}

					// Evidence links (still openable even after leaving 24h window)
					for _, ev := range pick.Evidence[:min(3, len(pick.Evidence))] {
						a.deskReference(Item{ID: ev.ID, Title: ev.Title, URL: ev.URL, OriginSource: ev.Source})
					}

					// Actions: create linked draft + post-hoc verdict
					deskRow(func() {
						quietButton(tr("Draft from pick")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(12)).Tooltip(tr("Start a manual draft linked to this historical topic and its sources.")).OnClick(a.action(func() {
							a.createManualTopicDraft(pick.Title, pick.TopicID, "", pick.Evidence)
						}))
						ui.Spacer().Style(s.Grow(1))
						worthActive := pick.Verdict == "worth"
						irrActive := pick.Verdict == "irrelevant"
						pill(tr("Worth covering"), worthActive).OnClick(a.action(func() {
							next := "worth"
							if worthActive {
								next = ""
							}
							a.saveTopicFeedback(board.Day, pick.TopicID, next)
						}))
						pill(tr("Irrelevant"), irrActive).OnClick(a.action(func() {
							next := "irrelevant"
							if irrActive {
								next = ""
							}
							a.saveTopicFeedback(board.Day, pick.TopicID, next)
						}))
					})
				})
			}
		})
	})
}

func (a *App) saveTopicFeedback(day, topicID, verdict string) {
	d := &a.desk
	if d.active.ID == 0 || day == "" || topicID == "" {
		return
	}
	seq := d.seq
	path := fmt.Sprintf("/api/workspaces/%d/feedback", d.active.ID)
	payload := map[string]string{"day": day, "topic_id": topicID, "verdict": verdict}
	go func() {
		err := a.client.post(path, payload, nil)
		a.post(func() {
			if d.seq != seq {
				return
			}
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			for bi := range d.dailyBoards {
				if d.dailyBoards[bi].Day != day {
					continue
				}
				for pi := range d.dailyBoards[bi].Picks {
					if d.dailyBoards[bi].Picks[pi].TopicID == topicID {
						d.dailyBoards[bi].Picks[pi].Verdict = verdict
					}
				}
			}
		})
	}()
}

func (a *App) createManualTopicDraft(title, topicID, notes string, evidence []curation.Evidence) {
	d := &a.desk
	if d.active.ID == 0 || d.managing {
		return
	}
	d.managing = true
	seq := d.seq
	body := ""
	if strings.TrimSpace(notes) != "" {
		body = strings.TrimSpace(notes) + "\n\n"
	}
	if len(evidence) > 0 {
		body += "## " + tr("Sources") + "\n"
		for _, ev := range evidence[:min(5, len(evidence))] {
			body += fmt.Sprintf("- [%s](%s)\n", orDefault(ev.Title, ev.URL), ev.URL)
		}
	}
	payload := map[string]any{
		"title":    strings.TrimSpace(title),
		"draft":    body,
		"topic_id": topicID,
		"format":   "article",
		"evidence": evidence,
	}
	path := fmt.Sprintf("/api/workspaces/%d/drafts", d.active.ID)
	go func() {
		var saved curation.Result
		err := a.client.post(path, payload, &saved)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.managing = false
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			d.results = append([]curation.Result{saved}, d.results...)
			d.navigate("history")
			d.output = 0
			d.detail = true
			a.notify(tr("Linked draft created"))
		})
	}()
}

func (a *App) retryFailedSources() {
	d := &a.desk
	if d.taskBusy() || d.active.ID == 0 {
		return
	}
	var failedIDs []string
	for _, src := range d.sources {
		if src.Enabled && src.LastError != "" {
			failedIDs = append(failedIDs, src.ID)
		}
	}
	if len(failedIDs) == 0 {
		a.collectDesk()
		return
	}
	a.collectDeskSources(failedIDs, tr("Retrying %d failed sources…", len(failedIDs)), "")
}

func (a *App) retryDeskSource(sourceID, name string) {
	if sourceID == "" {
		return
	}
	a.collectDeskSources([]string{sourceID}, tr("Fetching %s…", name), name)
}

func (a *App) collectDeskSources(ids []string, note, singleName string) {
	d := &a.desk
	if d.taskBusy() || d.active.ID == 0 || len(ids) == 0 {
		return
	}
	d.collecting = true
	d.statusNote = note
	seq := d.seq
	wsID := d.active.ID
	a.startDeskActivityPoll(wsID, seq)
	go func() {
		var resp curation.WorkspaceCollectResponse
		err := a.client.postLong(fmt.Sprintf("/api/workspaces/%d/collect", wsID), map[string]any{"source_ids": ids}, &resp)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.collecting = false
			d.statusNote = ""
			a.refreshDeskActivity(wsID, seq)
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			if singleName != "" && len(resp.Results) == 1 {
				res := resp.Results[0]
				if res.Error != "" || res.Status == "error" {
					msg := res.Error
					if msg == "" {
						msg = res.Summary
					}
					if msg == "" {
						msg = tr("fetch failed")
					}
					a.notifyErr(tr("%s failed: %s", singleName, msg))
				} else {
					a.notify(tr("%s fetched · +%d new · %d updated", singleName, res.Added, res.Updated))
				}
			}
			a.openDesk(wsID, false)
		})
	}()
}

func (a *App) triggerBackgroundSync(wsID int64, seq int) {
	d := &a.desk
	if wsID == 0 || d.syncing || d.active.Archived {
		return
	}
	if d.lastSyncWS == wsID && time.Since(d.lastSyncAt) < 3*time.Minute {
		return
	}
	d.syncing = true
	d.lastSyncWS = wsID
	d.lastSyncAt = time.Now()
	go func() {
		var resp struct {
			Sync scheduler.CatchUpSummary `json:"sync"`
		}
		err := a.client.postLong(fmt.Sprintf("/api/workspaces/%d/sync", wsID), nil, &resp)
		a.post(func() {
			if a.desk.seq != seq || a.desk.active.ID != wsID {
				return
			}
			a.desk.syncing = false
			if err != nil {
				return
			}
			if resp.Sync.Added > 0 || resp.Sync.Fetched > 0 {
				// Refresh only if user is not actively editing drafts, notes, or chat.
				if !a.desk.savingDrafts() && !a.desk.editing && !a.desk.history && !a.desk.chat && a.desk.setupTab == "" {
					a.openDesk(wsID, false)
				}
			}
		})
	}()
}

// syncDraftLatestRevision fetches the latest revision of a conflicted draft
// from the server so the user can retry saving their local text cleanly.
func (a *App) syncDraftLatestRevision(draftID int64) {
	d := &a.desk
	if d.active.ID == 0 || draftID <= 0 {
		return
	}
	seq := d.seq
	path := fmt.Sprintf("/api/workspaces/%d/results", d.active.ID)
	go func() {
		var latest []curation.Result
		err := a.client.get(path, &latest)
		a.post(func() {
			if d.seq != seq {
				return
			}
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			for _, remote := range latest {
				if remote.ID != draftID {
					continue
				}
				for i := range d.results {
					if d.results[i].ID == draftID {
						d.results[i].Revision = remote.Revision
						if st := d.saves[draftID]; st != nil {
							st.conflict = false
							st.err = ""
						}
						a.notify(tr("Synced latest revision — click Retry save to apply your local text, or Save as copy."))
						return
					}
				}
			}
		})
	}()
}
