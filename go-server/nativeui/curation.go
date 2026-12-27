package nativeui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appcur "go-server/internal/application/curation"
	domainitem "go-server/internal/domain/item"
)

var (
	ruleMatchTypes = []string{"keyword", "source_id", "author", "domain"}
	ruleActionIDs  = []string{"mute", "vip", "tag", "boost"}
)

// Label lists are built per frame so they follow the interface language chosen
// at runtime rather than freezing at package init.
func ruleMatchLabels() []string {
	return []string{tr("Keyword"), tr("Source ID"), tr("Author"), tr("Domain")}
}

func ruleActionNames() []string {
	return []string{tr("Mute (skip AI)"), tr("VIP (must-read)"), tr("Auto-tag"), tr("Boost score")}
}

func ruleMatchLabel(id string) string {
	for i, v := range ruleMatchTypes {
		if v == id {
			return ruleMatchLabels()[i]
		}
	}
	return id
}

func ruleActionLabel(id string) string {
	for i, v := range ruleActionIDs {
		if v == id {
			return ruleActionNames()[i]
		}
	}
	return id
}

// --- Sidebar Custom Channels ---

func (a *App) sidebarChannels() {
	if len(a.customFeeds) == 0 {
		return
	}

	a.navSection(tr("Channels"), func() {
		for _, cf := range a.customFeeds {
			feed := cf
			active := a.view == "library" && a.activeCustomFeedID == feed.ID
			row := ui.Row().Style(style.Align(style.Center), style.Gap(4), style.Radius(8), style.Padding(5, 8), ui.Animate(microTransition()))
			if active {
				row.Style(style.Background(style.Palette.Accent.Alpha(0.14)))
			} else {
				row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			}
			row.Children(func() {
				btn := ui.ButtonBase().Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Cursor(style.CursorPointer)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Icon(iconRSS).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Accent))
						txt := ui.Text(feed.Name).Style(style.FontSize(12.5), style.MaxLines(1), style.Grow(1))
						if active {
							txt.Style(style.FontWeight(650)).Style(style.TextColor(style.Palette.Accent))
						} else {
							txt.Style(style.FontWeight(500)).Style(style.TextColor(style.Palette.Text))
						}
					})
				})
				btn.OnClick(a.action(func() {
					a.openCustomFeed(feed)
				}))
				{
					del := ui.ButtonBase().Label(tr("Delete channel %s", feed.Name)).
						Tooltip(tr("Delete channel %s (undo available)", feed.Name)).
						Style(style.Padding(1, 5), style.Radius(5), style.TextColor(textFaint()), style.Cursor(style.CursorPointer)).Children(func() {
						ui.Text("×").Style(style.FontSize(12), style.FontWeight(600))
					})
					del.Style(style.Hover(style.TextColor(style.Palette.Danger)))
					del.OnClick(a.action(func() {
						a.deleteCustomFeed(feed)
					}))
				}
			})
		}
	})
}

func (a *App) openCustomFeed(feed CustomFeed) {
	a.activeCustomFeedID = feed.ID
	f := a.filters["library"]
	if f == nil {
		f = newFilter()
		a.filters["library"] = f
	}
	f.Mode = orDefault(feed.Filter.Mode, "all")
	f.Query = feed.Filter.Query
	f.SourceID = feed.Filter.SourceID
	f.SourceCategory = feed.Filter.SourceCategory
	f.AICategory = feed.Filter.AICategory
	f.ContentType = feed.Filter.ContentType
	if feed.Filter.ScoreMin > 0 {
		f.ScoreMin = feed.Filter.ScoreMin
	} else {
		f.ScoreMin = 7
	}
	if feed.Filter.OnlyToday {
		f.Since = startOfToday()
	} else {
		f.Since = ""
	}
	a.clusterStories = feed.Filter.Cluster
	a.selectedItemID = 0
	a.navigate("library")
	a.reloadItems("library")
}

func (a *App) openSaveFeedDialog(fromView string) {
	a.saveFeedFromView = fromView
	a.saveFeedName = ""
	a.saveFeedDialogOpen = true
}

func (a *App) saveFeedDialog() {
	a.modal(&a.saveFeedDialogOpen, func() {
		ui.Column().Style(style.MinWidth(400), style.MaxWidth(440), style.Padding(6), style.Gap(14)).Children(func() {
			ui.Text(tr("Save as channel")).Style(style.FontSize(18), style.FontWeight(700))
			hint(tr("Pin the current filters to the sidebar as a one-click custom feed."))
			ui.Field(tr("Channel name"), func() {
				textInput(&a.saveFeedName).Placeholder(tr("e.g. AI Agents / Must-Reads")).AutoFocus().Style(style.MaxWidth(360))
			})
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				quietButton(tr("Cancel")).OnClick(a.action(func() {
					a.saveFeedDialogOpen = false
				}))
				primaryButton(tr("Save"), false).OnClick(a.action(func() {
					name := strings.TrimSpace(a.saveFeedName)
					if name == "" {
						a.notifyErr(tr("A name is required"))
						return
					}
					srcView := a.saveFeedFromView
					if srcView == "" {
						srcView = "library"
					}
					cur := a.filters[srcView]
					if cur == nil {
						cur = newFilter()
					}
					cf := CustomFeed{
						ID:   slugify(name),
						Name: name,
						Filter: CustomFeedFilter{
							Mode:           cur.Mode,
							Query:          cur.Query,
							SourceID:       cur.SourceID,
							SourceCategory: cur.SourceCategory,
							AICategory:     cur.AICategory,
							ContentType:    cur.ContentType,
							ScoreMin:       cur.ScoreMin,
							OnlyToday:      srcView == "today",
							Cluster:        a.clusterStories,
						},
					}
					a.saveFeedDialogOpen = false
					a.runAsync(tr("Channel saved"), func() error {
						if _, err := a.client.saveCustomFeed(cf); err != nil {
							return err
						}
						feeds, _ := a.client.listCustomFeeds()
						a.post(func() {
							a.customFeeds = feeds
							a.activeCustomFeedID = cf.ID
						})
						return nil
					})
				}))
			})
		})
	})
}

func (a *App) deleteCustomFeed(feed CustomFeed) {
	a.runAsync("", func() error {
		if err := a.client.deleteCustomFeed(feed.ID); err != nil {
			return err
		}
		feeds, _ := a.client.listCustomFeeds()
		a.post(func() {
			a.customFeeds = feeds
			if a.activeCustomFeedID == feed.ID {
				a.activeCustomFeedID = ""
			}
			a.toasts = append(a.toasts, toastMsg{
				Text:   tr("Channel deleted"),
				Action: tr("Undo"),
				OnAction: func() {
					a.runAsync(tr("Channel restored"), func() error {
						_, err := a.client.saveCustomFeed(feed)
						if err == nil {
							if feeds, listErr := a.client.listCustomFeeds(); listErr == nil {
								a.post(func() { a.customFeeds = feeds })
							}
						}
						return err
					})
				},
			})
		})
		return nil
	})
}

// --- Read Later View ---

func (a *App) readLaterView() ui.Element {
	return ui.ScrollView().TrackScroll(a.scrollState("page:readlater")).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Padding(24, 30), style.Gap(16)).Children(func() {
			a.errorBanner()
			items := a.readLaterItems
			ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
				ui.Column().Style(style.Gap(3), style.Grow(1)).Children(func() {
					ui.Text(tr("Read Later")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3))
					count := a.stats.ReadLaterCount
					if count == 0 && !a.statsRefresh.loaded {
						count = len(items)
					}
					ui.Textf(trn(count, "%s item saved", "%s items saved"), formatCount(count)).Style(style.FontSize(11.5), style.TextColor(textSoft()))
				})
				quietButton(tr("Refresh")).OnClick(a.action(func() {
					a.reloadView("readlater")
				}))
			})
			if len(items) == 0 {
				emptyState(tr("Nothing in Read Later"), tr("Press L or click “Later” on any card to queue articles for deep reading."))
				return
			}
			a.feedPanel(items)
			a.loadMoreRow("readlater")
		})
	})
}

// --- Unhealthy Sources Alert Banner ---

func (a *App) unhealthySourcesBanner() {
	if len(a.unhealthySources) == 0 {
		return
	}

	ui.Row().Style(style.Padding(12, 16), style.Gap(12), style.Align(style.Center), style.Radius(12), style.Background(style.Palette.
		Danger.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(style.Palette.
		Danger.Alpha(0.28))).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			title := fmt.Sprintf(trn(len(a.unhealthySources), "%d source needs attention", "%d sources need attention"), len(a.unhealthySources))
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(650), style.TextColor(style.Palette.Danger))
			names := make([]string, 0, len(a.unhealthySources))
			for i, s := range a.unhealthySources {
				if i >= 3 {
					names = append(names, "…")
					break
				}
				reason := sourceHealthLabel(s.HealthState)
				if s.HealthState != "auth_expired" && s.HealthMessage != "" {
					reason = truncate(s.HealthMessage, 48)
				}
				names = append(names, fmt.Sprintf("%s (%s)", s.Name, reason))
			}
			ui.Text(strings.Join(names, " · ")).Style(style.FontSize(11.5), style.TextColor(textSoft()), style.MaxLines(2))
		})
		if len(a.unhealthySources) == 1 {
			quietButton(tr("Retry")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
				first := a.unhealthySources[0]
				a.runAsync(tr("Retrying source"), func() error {
					err := a.client.runSource(first.ID)
					a.post(a.refreshAfterFetch)
					return err
				})
			}))
		}
		quietButton(tr("View affected sources")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
			a.viewAffectedSources()
		}))
	})
}

// --- Quick Actions: Read Later, Feedback, Batch Read ---

func (a *App) toggleReadLater(it Item) {
	nextStatus := 2
	msg := tr("Saved to Read Later")
	if it.ReadStatus == 2 {
		nextStatus = 1
		msg = tr("Removed from Read Later")
	}
	a.setItemReadStatus(it, nextStatus, msg)
}

func (a *App) setItemReadStatus(it Item, status int, message string) {
	a.runAsync(message, func() error {
		if err := a.client.markReadStatus(it.ID, status); err != nil {
			return err
		}
		a.post(func() {
			a.patchItemStatus(it.ID, status)
			if status == 2 {
				for _, saved := range a.readLaterItems {
					if saved.ID == it.ID {
						return
					}
				}
				it.ReadStatus = status
				a.readLaterItems = append([]Item{it}, a.readLaterItems...)
			}
		})
		return nil
	})
}

func (a *App) patchItemStatus(id int64, status int) {
	patch := func(items []Item) {
		for i := range items {
			if items[i].ID == id {
				items[i].ReadStatus = status
			}
		}
	}
	patch(a.items)
	patch(a.todayPicks)
	for _, items := range a.viewItems {
		patch(items)
	}
	if a.reader.Item != nil && a.reader.Item.ID == id {
		a.reader.Item.ReadStatus = status
	}
	if status == 2 {
		patch(a.readLaterItems)
	} else {
		a.readLaterItems = slices.DeleteFunc(a.readLaterItems, func(it Item) bool { return it.ID == id })
	}
	a.refreshContentAfterWrite()
}

func (a *App) submitItemFeedback(it Item, action string) {
	msg := tr("Feedback saved")
	if action == "like" {
		msg = tr("We'll show more like this")
	} else if action == "dislike" {
		msg = tr("Hidden from stream")
	}
	success := msg
	if action == "dislike" {
		success = "" // the undo toast replaces the plain success toast
	}
	a.runAsync(success, func() error {
		if err := a.client.submitFeedback(it.ID, action, ""); err != nil {
			return err
		}
		if action == "dislike" {
			a.post(func() {
				a.removeItemLocally(it.ID)
				a.toasts = append(a.toasts, toastMsg{
					Text:   msg,
					Action: tr("Undo"),
					OnAction: func() {
						a.runAsync(tr("Restored to stream"), func() error {
							if err := a.client.submitFeedback(it.ID, "undo_dislike", ""); err != nil {
								return err
							}
							a.post(a.refreshContentAfterWrite)
							return nil
						})
					},
				})
			})
		}
		return nil
	})
}

func (a *App) removeItemLocally(id int64) {
	filterOut := func(in []Item) []Item {
		out := make([]Item, 0, len(in))
		for _, it := range in {
			if it.ID != id {
				out = append(out, it)
			}
		}
		return out
	}
	a.items = filterOut(a.items)
	a.todayPicks = filterOut(a.todayPicks)
	for view, items := range a.viewItems {
		a.viewItems[view] = filterOut(items)
	}
	a.readLaterItems = filterOut(a.readLaterItems)
	a.refreshContentAfterWrite()
}

func (a *App) markAllRead(view string) {
	var f Filter
	if current := a.filters[view]; current != nil {
		f = *current
	}
	since := f.Since
	if view == "today" && since == "" {
		since = startOfToday()
	}
	a.runAsync("", func() error {
		ids, err := a.client.markReadBatchIDs(f, since)
		if err != nil {
			return err
		}
		a.post(func() {
			a.refreshContentAfterWrite()
			if a.view == view {
				a.reloadItems(view)
			}
			if len(ids) > 0 {
				a.toasts = append(a.toasts, toastMsg{
					Text:   tr("Marked %d items as read", len(ids)),
					Action: tr("Undo"),
					OnAction: func() {
						a.runAsync(tr("Restored to unread"), func() error {
							if err := a.client.setItemsReadStatus(ids, false); err != nil {
								return err
							}
							a.post(a.refreshContentAfterWrite)
							return nil
						})
					},
				})
			}
		})
		return nil
	})
}

func (a *App) itemQuickActions(it Item) {
	ui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		laterLabel, laterColor := tr("Later"), textFaint()
		if it.ReadStatus == 2 {
			laterLabel, laterColor = tr("Remove later"), style.Palette.Accent
		}
		itemActionButton(iconReadLater, laterLabel, laterColor).OnClick(a.action(func() {
			a.toggleReadLater(it)
		}))
		itemActionButton(iconThumbUp, tr("Like"), textFaint()).OnClick(a.action(func() {
			a.submitItemFeedback(it, "like")
		}))
		starLabel, starColor := tr("Star"), textFaint()
		if it.Starred == 1 {
			starLabel, starColor = tr("Unstar"), style.Hex("#e5a83b")
		}
		itemActionButton(starIcon(it.Starred == 1), starLabel, starColor).OnClick(a.action(func() {
			a.toggleStar(it)
		}))
		// Dislike hides the item from the stream, so keep it apart from the
		// reversible triage actions and say so on hover.
		verticalDivider().Style(style.Height(16), style.Margin(0, 3))
		itemActionButton(iconThumbDown, tr("Hide from stream"), textFaint()).
			Tooltip(tr("Hide this item from the stream (undo available)")).
			OnClick(a.action(func() {
				a.submitItemFeedback(it, "dislike")
			}))
	})
}

func itemActionButton(icon *ui.SVG, label string, color style.Color) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(style.Width(24), style.Height(24), style.Padding(0), style.NoShrink(true),
			style.Align(style.Center), style.Justify(style.Center), style.Radius(6),
			style.TextColor(color), ui.Animate(microTransition()),
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Pressed(style.Background(style.Palette.SurfacePressed), style.Scale(0.94))).
		Children(func() {
			ui.Icon(icon).Style(style.Width(14), style.Height(14)).
				ContentTransition(ui.ContentTransition{Animation: ui.Animation{Duration: motionMicro, Ease: easeMicro}})
		})
}

// --- Cross-Source Story Clustering ---

func clusterFeedItems(items []Item) []StoryCluster {
	if len(items) <= 1 {
		out := make([]StoryCluster, len(items))
		for i, it := range items {
			out[i] = StoryCluster{Primary: it}
		}
		return out
	}
	byID := make(map[int64]Item, len(items))
	domainItems := make([]domainitem.ScrapedItemWithAI, len(items))
	for i, it := range items {
		byID[it.ID] = it
		domainItems[i] = domainitem.ScrapedItemWithAI{
			ScrapedItem: domainitem.ScrapedItem{
				ID:           it.ID,
				SourceID:     it.SourceID,
				OriginSource: it.OriginSource,
				Title:        it.Title,
				URL:          it.URL,
				Content:      it.Content,
				PublishedAt:  it.PublishedAt,
				FetchedAt:    it.FetchedAt,
			},
			QualityScore:   it.QualityScore,
			RelevanceScore: it.RelevanceScore,
			RuleFlags:      it.RuleFlags,
		}
	}
	clustered := appcur.ClusterItems(domainItems)
	out := make([]StoryCluster, len(clustered))
	for i, cl := range clustered {
		sc := StoryCluster{Primary: byID[cl.Primary.ID]}
		if len(cl.Related) > 0 {
			sc.Related = make([]Item, len(cl.Related))
			for j, rel := range cl.Related {
				sc.Related[j] = byID[rel.ID]
			}
		}
		out[i] = sc
	}
	return out
}

// --- Settings Tab: Interests & Rules ---

func (a *App) ensureCurationLoaded() {
	if a.curationLoaded {
		return
	}
	a.curationLoaded = true
	go func() {
		profile, _ := a.client.getInterestProfile()
		rules, _ := a.client.listCurationRules()
		a.post(func() {
			a.interestFocus = strings.Join(profile.FocusTopics, ", ")
			a.interestTracking = strings.Join(profile.TrackingEvents, ", ")
			a.interestMuted = strings.Join(profile.MutedTopics, ", ")
			a.interestPref = profile.DailyPreference
			a.curationRules = rules
		})
	}()
}

func splitCommaTopics(raw string) []string {
	raw = strings.ReplaceAll(raw, "，", ",")
	raw = strings.ReplaceAll(raw, "\n", ",")
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) interestsSettingsTab() {
	a.ensureCurationLoaded()

	a.settingsSection(tr("Personal Interest Profile"), tr("Guides AI relevance scoring and daily digest selection so Grabby acts like your personal editor."), func() {
		ui.Form(func() {
			ui.Field(tr("Focus topics"), func() {
				textInput(&a.interestFocus).Placeholder(tr("e.g. AI Agents, Go, Indie Hacking")).Style(style.MaxWidth(520))
			})
			ui.Field(tr("Tracking events"), func() {
				textInput(&a.interestTracking).Placeholder(tr("e.g. Claude 4.5, WWDC, Q4 Earnings")).Style(style.MaxWidth(520))
			})
			ui.Field(tr("Muted topics"), func() {
				textInput(&a.interestMuted).Placeholder(tr("e.g. Crypto scams, Celebrity gossip")).Style(style.MaxWidth(520))
			})
			ui.Field(tr("Editorial preference"), func() {
				textArea(&a.interestPref).Placeholder(tr("e.g. Prefer primary sources, benchmarks, and technical deep dives over PR announcements.")).Style(style.Height(72), style.MaxWidth(520))
			})
		})
		ui.Row().Style(style.Gap(8)).Children(func() {
			primaryButton(tr("Save profile"), false).OnClick(a.action(func() {
				profile := UserInterestProfile{
					FocusTopics:     splitCommaTopics(a.interestFocus),
					TrackingEvents:  splitCommaTopics(a.interestTracking),
					MutedTopics:     splitCommaTopics(a.interestMuted),
					DailyPreference: strings.TrimSpace(a.interestPref),
				}
				a.runAsync(tr("Interest profile saved"), func() error {
					return a.client.saveInterestProfile(profile)
				})
			}))
		})
	})

	a.settingsSection(tr("Curation Rules"), tr("Deterministic rules evaluated before AI: mute noisy keywords to save tokens, or mark VIP sources as must-read."), func() {
		if a.newRuleMatchType == "" {
			a.newRuleMatchType = ruleMatchTypes[0]
		}
		if a.newRuleAction == "" {
			a.newRuleAction = ruleActionIDs[0]
		}
		matchLabel := ruleMatchLabel(a.newRuleMatchType)
		actionLabel := ruleActionLabel(a.newRuleAction)

		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			matchLabels, actionLabels := ruleMatchLabels(), ruleActionNames()
			selectInput(&matchLabel, matchLabels).Style(style.MaxWidth(130)).OnChange(a.action(func() {
				for i, l := range matchLabels {
					if l == matchLabel {
						a.newRuleMatchType = ruleMatchTypes[i]
					}
				}
			}))
			textInput(&a.newRuleMatchValue).Placeholder(tr("Match value")).Style(style.MaxWidth(180))
			selectInput(&actionLabel, actionLabels).Style(style.MaxWidth(150)).OnChange(a.action(func() {
				for i, l := range actionLabels {
					if l == actionLabel {
						a.newRuleAction = ruleActionIDs[i]
					}
				}
			}))
			if a.newRuleAction == "tag" {
				textInput(&a.newRuleActionValue).Placeholder(tr("Tag name")).Style(style.MaxWidth(110))
			}
			primaryButton(tr("Add rule"), false).OnClick(a.action(func() {
				val := strings.TrimSpace(a.newRuleMatchValue)
				if val == "" {
					a.notifyErr(tr("Match value is required"))
					return
				}
				rule := CurationRule{
					Name:        fmt.Sprintf("%s: %s", a.newRuleAction, val),
					Enabled:     true,
					MatchType:   a.newRuleMatchType,
					MatchValue:  val,
					Action:      a.newRuleAction,
					ActionValue: strings.TrimSpace(a.newRuleActionValue),
				}
				a.newRuleMatchValue = ""
				a.newRuleActionValue = ""
				a.runAsync(tr("Rule added"), func() error {
					if _, err := a.client.createCurationRule(rule); err != nil {
						return err
					}
					rules, _ := a.client.listCurationRules()
					a.post(func() { a.curationRules = rules })
					return nil
				})
			}))
		})

		if len(a.curationRules) == 0 {
			hint(tr("No rules yet. Add a VIP source or muted keyword above."))
		} else {
			flatPanel(func() {
				for i, r := range a.curationRules {
					rule := r
					if i > 0 {
						ui.Divider()
					}
					ui.Row().Style(style.Padding(10, 14), style.Gap(10), style.Align(style.Center)).Children(func() {
						accentChip(ruleActionLabel(rule.Action))
						softChip(ruleMatchLabel(rule.MatchType))
						ui.Text(rule.MatchValue).Style(style.FontSize(12.5), style.FontWeight(550), style.Grow(1), style.MaxLines(1))
						if rule.ActionValue != "" {
							softChip(rule.ActionValue)
						}
						quietButton(tr("Delete")).Style(style.FontSize(11), style.TextColor(style.Palette.Danger)).OnClick(a.action(func() {
							a.runAsync("", func() error {
								if err := a.client.deleteCurationRule(rule.ID); err != nil {
									return err
								}
								rules, _ := a.client.listCurationRules()
								a.post(func() {
									a.curationRules = rules
									a.toasts = append(a.toasts, toastMsg{
										Text:   tr("Rule deleted"),
										Action: tr("Undo"),
										OnAction: func() {
											a.runAsync(tr("Rule restored"), func() error {
												_, err := a.client.createCurationRule(rule)
												if err == nil {
													if rules, listErr := a.client.listCurationRules(); listErr == nil {
														a.post(func() { a.curationRules = rules })
													}
												}
												return err
											})
										},
									})
								})
								return nil
							})
						}))
					})
				}
			})
		}
	})
}
