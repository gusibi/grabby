package nativeui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-server/internal/domain/curation"
)

func (a *App) openSelectionAudit() {
	d := &a.desk
	d.navigate("audit")
	if d.active.ID != 0 {
		a.loadSelectionAudit(d.active.ID)
	}
}

func (a *App) loadSelectionAudit(wsID int64) {
	d := &a.desk
	if wsID == 0 {
		return
	}
	d.auditLoading = true
	d.auditErr = ""
	seq := d.seq
	path := fmt.Sprintf("/api/workspaces/%d/selection-audit", wsID)
	go func() {
		var audit curation.SelectionAudit
		err := a.client.get(path, &audit)
		a.post(func() {
			if d.seq != seq || d.active.ID != wsID {
				return
			}
			d.auditLoading = false
			if err != nil {
				d.auditErr = err.Error()
				return
			}
			d.audit = &audit
		})
	}()
}

func (a *App) setAuditOverride(itemID int64, action string) {
	d := &a.desk
	if d.active.ID == 0 || itemID <= 0 || d.auditSaving {
		return
	}
	d.auditSaving = true
	wsID := d.active.ID
	seq := d.seq
	path := fmt.Sprintf("/api/workspaces/%d/items/override", wsID)
	payload := map[string]any{"item_id": itemID, "action": action}
	go func() {
		err := a.client.post(path, payload, nil)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.auditSaving = false
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			switch action {
			case "include":
				a.notify(tr("Restored to the candidate pool"))
			case "mute":
				a.notify(tr("Muted · future fetches will skip this item"))
			default:
				a.notify(tr("Manual override cleared"))
			}
			a.openDesk(wsID, false)
		})
	}()
}

func auditFetchStatusLabel(st string) string {
	switch st {
	case "stored":
		return tr("Latest: new")
	case "updated":
		return tr("Latest: updated")
	case "kept_existing":
		return tr("Latest: unchanged")
	case "skipped", "no_public_text":
		return tr("Latest: skipped")
	case "failed":
		return tr("Latest: failed")
	case "pending":
		return tr("Latest: pending")
	default:
		return ""
	}
}

func (a *App) deskAuditPage() {
	d := &a.desk
	if d.audit == nil && !d.auditLoading && d.auditErr == "" && d.active.ID != 0 {
		a.loadSelectionAudit(d.active.ID)
	}

	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(0, 0, 18, 0), s.MaxWidth(860)).Children(func() {
			// Header & current workspace rules summary card
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(10)).Children(func() {
				deskRow(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						deskTitle(tr("Selection audit"))
						hint(tr("Explains why each item fetched or updated from this workspace's bound sources was selected or excluded."))
					})
					quietButton(tr("Edit scope & goals")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
						d.prepareDraftConfig()
						d.navigate("config")
					}))
					iconTextButton(iconRefresh, tr("Refresh")).Disabled(d.auditLoading).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
						a.loadSelectionAudit(d.active.ID)
					}))
				})

				if d.audit != nil {
					var rules []string
					if d.audit.Hours > 0 {
						rules = append(rules, tr("Window: %dh", d.audit.Hours))
					} else {
						rules = append(rules, tr("Window: unlimited"))
					}
					if d.audit.Include != "" {
						rules = append(rules, tr("Include: %s", truncate(d.audit.Include, 40)))
					}
					if d.audit.Exclude != "" {
						rules = append(rules, tr("Exclude: %s", truncate(d.audit.Exclude, 40)))
					}
					rules = append(rules, tr("Bound sources: %d", d.audit.BoundSources))
					ui.Row().Style(s.Padding(8, 10), s.Radius(8), s.Background(bgSubtle()), s.Wrap(true), s.Gap(6)).Children(func() {
						ui.Text(strings.Join(rules, " · ")).Style(s.FontSize(12), s.TextColor(textSoft()))
					})

					// Filter chips by status / specific reason
					ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
						pill(tr("All (%d)", d.audit.TotalChecked), d.auditFilter == "").OnClick(a.action(func() {
							d.auditFilter = ""
						}))
						pill(tr("Excluded (%d)", d.audit.ExcludedCount), d.auditFilter == "excluded").OnClick(a.action(func() {
							d.auditFilter = "excluded"
						}))
						pill(tr("Selected (%d)", d.audit.SelectedCount), d.auditFilter == "selected").OnClick(a.action(func() {
							d.auditFilter = "selected"
						}))
						for _, rc := range d.audit.ReasonCounts {
							if rc.Code == "selected" {
								continue
							}
							rc := rc
							pill(fmt.Sprintf("%s (%d)", rc.Label, rc.Count), d.auditFilter == rc.Code).OnClick(a.action(func() {
								if d.auditFilter == rc.Code {
									d.auditFilter = ""
								} else {
									d.auditFilter = rc.Code
								}
							}))
						}
					})
				}
			})

			if d.auditLoading && d.audit == nil {
				cardSurface(14).Style(s.Padding(20), s.Gap(8)).Children(func() {
					deskRow(func() {
						ui.Spinner()
						hint(tr("Analyzing recent items against workspace rules…"))
					})
				})
				return
			}
			if d.auditErr != "" {
				cardSurface(14).Style(s.Padding(16, 18), s.Gap(8)).Children(func() {
					ui.Text(d.auditErr).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger))
				})
				return
			}
			if d.audit == nil || len(d.audit.Items) == 0 {
				emptyState(tr("No recent items to audit"), tr("Fetch sources first to inspect why items were selected or excluded."))
				return
			}

			var filtered []curation.SelectionAuditItem
			for _, it := range d.audit.Items {
				switch d.auditFilter {
				case "":
					filtered = append(filtered, it)
				case "excluded":
					if it.Status == "excluded" {
						filtered = append(filtered, it)
					}
				case "selected":
					if it.Status == "selected" {
						filtered = append(filtered, it)
					}
				default:
					if it.ReasonCode == d.auditFilter {
						filtered = append(filtered, it)
					}
				}
			}
			if len(filtered) == 0 {
				emptyState(tr("No items match this filter"), tr("Try selecting another reason filter above."))
				return
			}

			cardSurface(14).Style(s.Padding(14, 16), s.Gap(8)).Children(func() {
				for _, it := range filtered {
					it := it
					rowBg := bgSubtle()
					if it.Status == "excluded" && it.FromLatestRun {
						rowBg = warm()
					}
					ui.Column().Style(s.Padding(10, 12), s.Radius(10), s.Background(rowBg), s.Gap(5)).Children(func() {
						deskRow(func() {
							// Status badge
							badgeText := tr("Excluded")
							badgeColor := orange()
							if it.Status == "selected" {
								badgeText = tr("Selected")
								badgeColor = s.Palette.Accent
							} else if it.Status == "ignored" {
								badgeText = tr("Ignored")
								badgeColor = textSoft()
							}
							if it.Override == "mute" {
								badgeText = tr("Muted")
							}
							ui.Text(badgeText).Style(s.FontSize(11), s.FontWeight(650), s.TextColor(badgeColor), s.Padding(2, 7), s.Radius(6), s.Background(badgeColor.Alpha(0.12)))

							if it.Override == "include" {
								softChip(tr("Restored by you"))
							}
							if it.FromLatestRun {
								if fl := auditFetchStatusLabel(it.FetchStatus); fl != "" {
									softChip(fl)
								}
							}
							if it.SourceName != "" {
								softChip(it.SourceName)
							}
							ui.Spacer().Style(s.Grow(1))
							if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
								metaLabel(tr("Published %s", it.PublishedAt.Local().Format("01-02 15:04")))
							} else if it.FetchedAt != nil && !it.FetchedAt.IsZero() {
								metaLabel(tr("Fetched %s", it.FetchedAt.Local().Format("01-02 15:04")))
							}
						})

						// Title (clickable to inspect in reader or browser)
						title := orDefault(it.Title, it.URL)
						if it.ItemID > 0 || it.URL != "" {
							ui.ButtonBase().Style(s.Padding(2, 0), s.Radius(4), s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
								ui.Text(title).Style(s.Width(s.Fill), s.FontSize(13), s.FontWeight(600), s.MaxLines(2))
							}).OnClick(a.action(func() {
								if it.ItemID > 0 {
									a.openReader(Item{ID: it.ItemID, Title: it.Title, URL: it.URL, OriginSource: it.SourceName})
								} else if it.URL != "" {
									_ = openExternal(it.URL)
								}
							}))
						} else {
							ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.MaxLines(2))
						}

						// Exclusion / selection reason(s)
						reasonColor := textSoft()
						if it.Status == "excluded" {
							reasonColor = orange()
						}
						if len(it.Reasons) > 1 {
							for idx, r := range it.Reasons {
								ui.Text(fmt.Sprintf("%d. %s", idx+1, r)).Style(s.FontSize(12), s.TextColor(reasonColor), s.MaxLines(3))
							}
						} else if it.Reason != "" {
							ui.Text(it.Reason).Style(s.FontSize(12), s.TextColor(reasonColor), s.MaxLines(3))
						}
						if it.ItemID > 0 {
							deskRow(func() {
								switch it.Override {
								case "include":
									quietButton(tr("Undo restore")).Disabled(d.auditSaving || d.busy).Style(s.FontSize(11), s.Padding(2, 6), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr("Remove the manual restore so normal rules apply again.")).OnClick(a.action(func() { a.setAuditOverride(it.ItemID, "clear") }))
									quietButton(tr("Mute")).Disabled(d.auditSaving || d.busy).Style(s.FontSize(11), s.Padding(2, 6), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr("Ignore this item in this workspace and in future fetches.")).OnClick(a.action(func() { a.setAuditOverride(it.ItemID, "mute") }))
								case "mute":
									quietButton(tr("Unmute")).Disabled(d.auditSaving || d.busy).Style(s.FontSize(11), s.Padding(2, 6), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr("Allow this item to be considered again.")).OnClick(a.action(func() { a.setAuditOverride(it.ItemID, "clear") }))
								default:
									if it.Status != "selected" {
										quietButton(tr("Restore to candidates")).Disabled(d.auditSaving || d.busy).Style(s.FontSize(11), s.Padding(2, 6), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr("Exclude from keyword/time limits and keep this item in the workspace candidate pool, including future refreshes.")).OnClick(a.action(func() { a.setAuditOverride(it.ItemID, "include") }))
									}
									if it.Status != "ignored" {
										quietButton(tr("Mute")).Disabled(d.auditSaving || d.busy).Style(s.FontSize(11), s.Padding(2, 6), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr("Ignore this item in this workspace and in future fetches.")).OnClick(a.action(func() { a.setAuditOverride(it.ItemID, "mute") }))
									}
								}
							})
						}
					})
				}
			})
		})
	})
}
