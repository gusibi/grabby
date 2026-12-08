package nativeui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	appcur "go-server/internal/application/curation"
	domainitem "go-server/internal/domain/item"
)

// --- Sidebar Custom Channels ---

func (a *App) sidebarChannels(c *ui.Context) {
	if len(a.customFeeds) == 0 {
		return
	}
	t := c.Theme()
	a.navSection(c, tr("Channels"), func() {
		for _, cf := range a.customFeeds {
			feed := cf
			active := a.view == "library" && a.activeCustomFeedID == feed.ID
			row := ui.Row(c).AlignItems(ui.Center).Gap(4).Radius(8).Padding(5, 8)
			if active {
				row.Background(t.Accent.Alpha(0.14))
			} else if row.Hovered() {
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				btn := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(0).Cursor(ui.CursorPointer).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconRSS).Size(13, 13).TextColor(t.Accent)
						txt := ui.Text(c, feed.Name).FontSize(12.5).MaxLines(1).Grow(1)
						if active {
							txt.FontWeight(650).TextColor(t.Accent)
						} else {
							txt.FontWeight(500).TextColor(t.Text)
						}
					})
				})
				if btn.Clicked() {
					a.openCustomFeed(feed)
				}
				if row.Hovered() {
					del := ui.ButtonBase(c).Padding(1, 5).Radius(5).TextColor(textFaint(c)).Cursor(ui.CursorPointer).Children(func() {
						ui.Text(c, "×").FontSize(12).FontWeight(600)
					})
					if del.Hovered() {
						del.TextColor(t.Danger)
					}
					if del.Clicked() {
						a.deleteCustomFeed(feed.ID)
					}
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
	a.selectedItemIdx = 0
	a.navigate("library")
	a.reloadItems("library")
}

func (a *App) openSaveFeedDialog(fromView string) {
	a.saveFeedFromView = fromView
	a.saveFeedName = ""
	a.saveFeedDialogOpen = true
}

func (a *App) saveFeedDialog(c *ui.Context) {
	if !a.saveFeedDialogOpen {
		return
	}
	ui.Modal(c, &a.saveFeedDialogOpen, func() {
		ui.Column(c).MinWidth(400).MaxWidth(440).Padding(6).Gap(14).Children(func() {
			ui.Text(c, tr("Save as channel")).FontSize(18).FontWeight(700)
			hint(c, tr("Pin the current filters to the sidebar as a one-click custom feed."))
			ui.Field(c, tr("Channel name"), func() {
				ui.TextInput(c, &a.saveFeedName).AutoFocus().Placeholder(tr("e.g. AI Agents / Must-Reads")).MaxWidth(360)
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if quietButton(c, tr("Cancel")).Clicked() {
					a.saveFeedDialogOpen = false
				}
				if primaryButton(c, tr("Save"), false).Clicked() {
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
						a.win.Update(func() {
							a.customFeeds = feeds
							a.activeCustomFeedID = cf.ID
						})
						return nil
					})
				}
			})
		})
	})
}

func (a *App) deleteCustomFeed(id string) {
	a.runAsync(tr("Channel deleted"), func() error {
		if err := a.client.deleteCustomFeed(id); err != nil {
			return err
		}
		feeds, _ := a.client.listCustomFeeds()
		a.win.Update(func() {
			a.customFeeds = feeds
			if a.activeCustomFeedID == id {
				a.activeCustomFeedID = ""
			}
		})
		return nil
	})
}

// --- Read Later View ---

func (a *App) readLaterView(c *ui.Context) ui.Element {
	return ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(24, 30).Gap(16).Children(func() {
			a.errorBanner(c)
			items := a.readLaterItems
			ui.Row(c).Gap(10).AlignItems(ui.End).Children(func() {
				ui.Column(c).Gap(3).Grow(1).Children(func() {
					ui.Text(c, tr("Read Later")).FontSize(17).FontWeight(650).LetterSpacing(-0.3)
					count := a.stats.ReadLaterCount
					if count == 0 && !a.statsRefresh.loaded {
						count = len(items)
					}
					ui.Text(c, fmt.Sprintf(trn(count, "%s item saved", "%s items saved"), formatCount(count))).FontSize(11.5).TextColor(textSoft(c))
				})
				if quietButton(c, tr("Refresh")).Clicked() {
					a.reloadView("readlater")
				}
			})
			if len(items) == 0 {
				emptyState(c, tr("Nothing in Read Later"), tr("Press L or click “Later” on any card to queue articles for deep reading."))
				return
			}
			a.feedPanel(c, items)
			a.loadMoreRow(c, "readlater")
		})
	})
}

// --- Unhealthy Sources Alert Banner ---

func (a *App) unhealthySourcesBanner(c *ui.Context) {
	if len(a.unhealthySources) == 0 {
		return
	}
	t := c.Theme()
	ui.Row(c).Padding(12, 16).Gap(12).AlignItems(ui.Center).Radius(12).
		Background(t.Danger.Alpha(0.08)).Border(1, t.Danger.Alpha(0.28)).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			title := fmt.Sprintf(trn(len(a.unhealthySources), "%d source needs attention", "%d sources need attention"), len(a.unhealthySources))
			ui.Text(c, title).FontSize(13).FontWeight(650).TextColor(t.Danger)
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
			ui.Text(c, strings.Join(names, " · ")).FontSize(11.5).TextColor(textSoft(c)).MaxLines(2)
		})
		if len(a.unhealthySources) == 1 && quietButton(c, tr("Retry")).FontSize(11.5).Clicked() {
			first := a.unhealthySources[0]
			a.runAsync(tr("Retrying source"), func() error {
				err := a.client.runSource(first.ID)
				a.win.Update(a.refreshAfterFetch)
				return err
			})
		}
		if quietButton(c, tr("View affected sources")).FontSize(11.5).Clicked() {
			a.viewAffectedSources()
		}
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
		a.win.Update(func() {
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
	a.runAsync(msg, func() error {
		if err := a.client.submitFeedback(it.ID, action, ""); err != nil {
			return err
		}
		if action == "dislike" {
			a.win.Update(func() {
				a.removeItemLocally(it.ID)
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
	a.runAsync(tr("Marked remaining items as read"), func() error {
		if _, err := a.client.markReadBatch(f.SourceID, f.SourceCategory, since); err != nil {
			return err
		}
		a.win.Update(func() {
			a.refreshContentAfterWrite()
			if a.view == view {
				a.reloadItems(view)
			}
		})
		return nil
	})
}

func (a *App) itemQuickActions(c *ui.Context, it Item) bool {
	t := c.Theme()
	clicked := false
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		laterLabel := tr("Later")
		if it.ReadStatus == 2 {
			laterLabel = tr("Remove later")
		}
		laterBtn := ui.ButtonBase(c).Padding(2, 6).Radius(6).Cursor(ui.CursorPointer).Children(func() {
			col := textFaint(c)
			if it.ReadStatus == 2 {
				col = t.Accent
			}
			ui.Text(c, laterLabel).FontSize(10.5).FontWeight(550).TextColor(col)
		})
		if laterBtn.Hovered() {
			laterBtn.Background(t.SurfaceHover)
		}
		if laterBtn.Clicked() {
			clicked = true
			a.toggleReadLater(it)
		}

		likeBtn := ui.ButtonBase(c).Padding(2, 5).Radius(6).Cursor(ui.CursorPointer).Children(func() {
			ui.Text(c, "👍").FontSize(10.5)
		})
		if likeBtn.Hovered() {
			likeBtn.Background(t.SurfaceHover)
		}
		if likeBtn.Clicked() {
			clicked = true
			a.submitItemFeedback(it, "like")
		}

		dislikeBtn := ui.ButtonBase(c).Padding(2, 5).Radius(6).Cursor(ui.CursorPointer).Children(func() {
			ui.Text(c, "👎").FontSize(10.5)
		})
		if dislikeBtn.Hovered() {
			dislikeBtn.Background(t.SurfaceHover)
		}
		if dislikeBtn.Clicked() {
			clicked = true
			a.submitItemFeedback(it, "dislike")
		}
	})
	return clicked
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
		a.win.Update(func() {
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

func (a *App) interestsSettingsTab(c *ui.Context) {
	a.ensureCurationLoaded()

	a.settingsSection(c, tr("Personal Interest Profile"), tr("Guides AI relevance scoring and daily digest selection so Grabby acts like your personal editor."), func() {
		ui.Form(c, func() {
			ui.Field(c, tr("Focus topics"), func() {
				ui.TextInput(c, &a.interestFocus).Placeholder(tr("e.g. AI Agents, Go, Indie Hacking")).MaxWidth(520)
			})
			ui.Field(c, tr("Tracking events"), func() {
				ui.TextInput(c, &a.interestTracking).Placeholder(tr("e.g. Claude 4.5, WWDC, Q4 Earnings")).MaxWidth(520)
			})
			ui.Field(c, tr("Muted topics"), func() {
				ui.TextInput(c, &a.interestMuted).Placeholder(tr("e.g. Crypto scams, Celebrity gossip")).MaxWidth(520)
			})
			ui.Field(c, tr("Editorial preference"), func() {
				ui.TextArea(c, &a.interestPref).Height(72).Placeholder(tr("e.g. Prefer primary sources, benchmarks, and technical deep dives over PR announcements.")).MaxWidth(520)
			})
		})
		ui.Row(c).Gap(8).Children(func() {
			if primaryButton(c, tr("Save profile"), false).Clicked() {
				profile := UserInterestProfile{
					FocusTopics:     splitCommaTopics(a.interestFocus),
					TrackingEvents:  splitCommaTopics(a.interestTracking),
					MutedTopics:     splitCommaTopics(a.interestMuted),
					DailyPreference: strings.TrimSpace(a.interestPref),
				}
				a.runAsync(tr("Interest profile saved"), func() error {
					return a.client.saveInterestProfile(profile)
				})
			}
		})
	})

	a.settingsSection(c, tr("Curation Rules"), tr("Deterministic rules evaluated before AI: mute noisy keywords to save tokens, or mark VIP sources as must-read."), func() {
		matchTypes := []string{"keyword", "source_id", "author", "domain"}
		matchLabels := []string{tr("Keyword"), tr("Source ID"), tr("Author"), tr("Domain")}
		if a.newRuleMatchType == "" {
			a.newRuleMatchType = "keyword"
		}
		matchLabel := matchLabels[0]
		for i, v := range matchTypes {
			if v == a.newRuleMatchType {
				matchLabel = matchLabels[i]
			}
		}

		actions := []string{"mute", "vip", "tag", "boost"}
		actionLabels := []string{tr("Mute (skip AI)"), tr("VIP (must-read)"), tr("Auto-tag"), tr("Boost score")}
		if a.newRuleAction == "" {
			a.newRuleAction = "mute"
		}
		actionLabel := actionLabels[0]
		for i, v := range actions {
			if v == a.newRuleAction {
				actionLabel = actionLabels[i]
			}
		}

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Select(c, &matchLabel, matchLabels).MaxWidth(130).Changed() {
				for i, l := range matchLabels {
					if l == matchLabel {
						a.newRuleMatchType = matchTypes[i]
					}
				}
			}
			ui.TextInput(c, &a.newRuleMatchValue).Placeholder(tr("Match value")).MaxWidth(180)
			if ui.Select(c, &actionLabel, actionLabels).MaxWidth(150).Changed() {
				for i, l := range actionLabels {
					if l == actionLabel {
						a.newRuleAction = actions[i]
					}
				}
			}
			if a.newRuleAction == "tag" {
				ui.TextInput(c, &a.newRuleActionValue).Placeholder(tr("Tag name")).MaxWidth(110)
			}
			if primaryButton(c, tr("Add rule"), false).Clicked() {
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
					a.win.Update(func() { a.curationRules = rules })
					return nil
				})
			}
		})

		if len(a.curationRules) == 0 {
			hint(c, tr("No rules yet. Add a VIP source or muted keyword above."))
		} else {
			flatPanel(c, func() {
				for i, r := range a.curationRules {
					rule := r
					if i > 0 {
						ui.Divider(c)
					}
					ui.Row(c).Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
						accentChip(c, strings.ToUpper(rule.Action))
						softChip(c, rule.MatchType)
						ui.Text(c, rule.MatchValue).FontSize(12.5).FontWeight(550).Grow(1).MaxLines(1)
						if rule.ActionValue != "" {
							softChip(c, rule.ActionValue)
						}
						if quietButton(c, tr("Delete")).FontSize(11).TextColor(c.Theme().Danger).Clicked() {
							a.runAsync(tr("Rule deleted"), func() error {
								if err := a.client.deleteCurationRule(rule.ID); err != nil {
									return err
								}
								rules, _ := a.client.listCurationRules()
								a.win.Update(func() { a.curationRules = rules })
								return nil
							})
						}
					})
				}
			})
		}
	})
}
