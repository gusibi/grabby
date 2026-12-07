package nativeui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// libraryStats is the archive at a glance. It is global, not filtered, so it
// sits above the results rather than inside them.
func (a *App) libraryStats(c *ui.Context) {
	connected := "—"
	if n := a.onlineBrowserCount(); n > 0 {
		connected = fmt.Sprint(n)
	}
	statsBar(c,
		statItem{Value: formatCount(a.stats.TotalCount), Label: tr("Archived")},
		statItem{Value: formatCount(a.stats.UnreadCount), Label: tr("Unread")},
		statItem{Value: formatCount(a.stats.StarredCount), Label: tr("Starred")},
		statItem{Value: connected, Label: tr("Browsers")},
	)
}

func (a *App) library(c *ui.Context) ui.Element {
	return ui.Column(c).Grow(1).Children(func() {
		ui.Column(c).Padding(20, 30, 12, 30).Gap(12).Shrink(0).Children(func() {
			a.errorBanner(c)
			a.searchBar(c, "library")
			a.filter(c, "library")
			a.contentTypeRow(c, "library")
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if quietButton(c, map[bool]string{true: tr("Grouped"), false: tr("Group stories")}[a.clusterStories]).FontSize(11.5).Clicked() {
					a.clusterStories = !a.clusterStories
				}
				if quietButton(c, tr("Save channel")).FontSize(11.5).Clicked() {
					a.openSaveFeedDialog("library")
				}
				if quietButton(c, tr("Mark all read")).FontSize(11.5).Clicked() {
					a.markAllRead("library")
				}
			})
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(0, 30, 32, 30).Gap(16).Children(func() {
				a.libraryStats(c)
				items := a.currentItems()
				if len(items) == 0 {
					emptyState(c, tr("No matching items"), tr("Try another source or type, or clear the filters."))
					return
				}
				a.feedPanel(c, items)
				a.loadMoreRow(c, "library")
			})
		})
	})
}

// contentTypeRow filters a feed by subscription source, content type and source
// category. Today and the library keep independent filters, so the row reads
// whichever view asks for it.
func (a *App) contentTypeRow(c *ui.Context, view string) {
	f := a.filters[view]
	if f == nil {
		return
	}
	types := []struct{ id, label string }{
		{"", tr("All types")}, {"article", tr("Article")}, {"podcast", tr("Podcast")}, {"youtube", tr("Video")}, {"tweet", tr("Tweet")},
	}
	sourceLabels, sourceIDs := a.sourceFilterOptions(f.SourceID)
	ui.Row(c).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
		if len(sourceLabels) > 1 {
			ui.Text(c, tr("Source")).FontSize(10.5).TextColor(textFaint(c)).LetterSpacing(0.3).Padding(0, 5, 0, 3)
			idx := 0
			for i, id := range sourceIDs {
				if id == f.SourceID {
					idx = i
					break
				}
			}
			selected := sourceLabels[idx]
			if ui.Select(c, &selected, sourceLabels).MaxWidth(240).Changed() {
				f.SourceID = sourceIDs[typeIdxFor(selected, sourceLabels)]
				a.reloadItems(view)
			}
			ui.Divider(c).Vertical().Height(14)
		}
		ui.Text(c, tr("Type")).FontSize(10.5).TextColor(textFaint(c)).LetterSpacing(0.3).Padding(0, 5, 0, 3)
		for _, ty := range types {
			ty := ty
			on := f.ContentType == ty.id
			pill(c, ty.label, on).OnClick(func() {
				if f.ContentType != ty.id {
					f.ContentType = ty.id
					a.reloadItems(view)
				}
			})
		}
		if len(a.stats.SourceCategories) > 0 {
			ui.Divider(c).Vertical().Height(14)
			ui.Text(c, tr("Topic")).FontSize(10.5).TextColor(textFaint(c)).LetterSpacing(0.3).Padding(0, 8, 0, 3)
			for _, name := range a.stats.SourceCategories {
				if name == "" {
					continue
				}
				name := name
				on := f.SourceCategory == name
				pill(c, categoryDisplay(name), on).OnClick(func() {
					if f.SourceCategory == name {
						f.SourceCategory = ""
					} else {
						f.SourceCategory = name
					}
					a.reloadItems(view)
				})
			}
		}
	})
}

// sourceFilterOptions builds the subscription-source choices. Sources with no
// content are hidden unless one is already selected, so the select stays short.
// Labels carry unread counts and are made unique even when two feeds share a
// name, because Select reports the chosen label.
func (a *App) sourceFilterOptions(selectedID string) ([]string, []string) {
	labels := []string{tr("All sources")}
	ids := []string{""}
	seen := map[string]int{}
	for _, sc := range a.stats.SourceCounts {
		if sc.Total == 0 && sc.ID != selectedID {
			continue
		}
		label := sc.Name
		switch {
		case sc.Unread > 0:
			label = fmt.Sprintf(tr("%s · %d unread"), sc.Name, sc.Unread)
		default:
			label = fmt.Sprintf(trn(sc.Total, "%s · %d item", "%s · %d items"), sc.Name, sc.Total)
		}
		seen[label]++
		if seen[label] > 1 {
			label = fmt.Sprintf("%s (%d)", label, seen[label])
		}
		labels = append(labels, label)
		ids = append(ids, sc.ID)
	}
	return labels, ids
}

func (a *App) sourceDisplayName(id string) string {
	for _, sc := range a.stats.SourceCounts {
		if sc.ID == id {
			return sc.Name
		}
	}
	for _, s := range a.sources {
		if s.ID == id {
			return s.Name
		}
	}
	return id
}

func (a *App) sourceContentCount(id string) (total, unread int) {
	for _, sc := range a.stats.SourceCounts {
		if sc.ID == id {
			return sc.Total, sc.Unread
		}
	}
	return 0, 0
}

func (a *App) feedGrid(c *ui.Context, items []Item, cols int) {
	ui.Grid(c).Columns(cols).Gap(16).Children(func() {
		for _, it := range items {
			a.itemCard(c, it)
		}
	})
}

// feedPanel draws the feed in the chosen layout. The layout that leaves
// drifts down as it fades while the one that arrives rises into place, so
// the card/list switch reads as one surface changing rather than a jump
// cut. The Transition keeps the fade but drops the drift when the desktop
// asks for less motion.
func (a *App) feedPanel(c *ui.Context, items []Item) {
	if a.clusterStories {
		clusters := clusterFeedItems(items)
		flatPanel(c, func() {
			for i, cl := range clusters {
				cluster := cl
				if i > 0 {
					ui.Divider(c)
				}
				a.itemRow(c, cluster.Primary)
				if len(cluster.Related) > 0 {
					if a.expandedClusters == nil {
						a.expandedClusters = map[int64]bool{}
					}
					expanded := a.expandedClusters[cluster.Primary.ID]
					ui.Row(c).Padding(4, 16, 8, 66).Gap(8).AlignItems(ui.Center).Children(func() {
						label := fmt.Sprintf(trn(len(cluster.Related), "+%d related perspective", "+%d related perspectives"), len(cluster.Related))
						if expanded {
							label = tr("Hide related")
						}
						if quietButton(c, label).FontSize(11).Clicked() {
							a.expandedClusters[cluster.Primary.ID] = !expanded
						}
					})
					if expanded {
						for _, rel := range cluster.Related {
							r := rel
							ui.Row(c).Padding(6, 16, 6, 66).Gap(8).AlignItems(ui.Center).Children(func() {
								softChip(c, shortSourceLabel(r))
								btn := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(0).Cursor(ui.CursorPointer).Children(func() {
									ui.Text(c, orDefault(r.Title, tr("Untitled"))).FontSize(12).TextColor(textSoft(c)).MaxLines(1)
								})
								if btn.Clicked() {
									a.openReader(r)
								}
							})
						}
					}
				}
			}
		})
		return
	}
	ui.Column(c).Key(a.layout).Transition(ui.ElementTransition{
		Duration:     200 * time.Millisecond,
		Ease:         ui.EaseOut,
		ExitDuration: 90 * time.Millisecond,
		Enter:        &ui.Motion{Y: 8},
		Exit:         &ui.Motion{},
	}).Children(func() {
		if a.layout == 1 {
			flatPanel(c, func() {
				for i, it := range items {
					if i > 0 {
						ui.Divider(c)
					}
					a.itemRow(c, it)
				}
			})
			return
		}
		a.feedGrid(c, items, a.cardColumns(c))
	})
}

func (a *App) itemCard(c *ui.Context, it Item) {
	t := c.Theme()
	bg := t.Surface
	if it.ReadStatus == 1 {
		bg = t.Surface.Mix(t.Background, 0.45)
	}
	titleColor := t.Text
	if it.ReadStatus == 1 {
		titleColor = t.TextMuted
	}
	card := ui.ButtonBase(c).Padding(0).Background(bg).Border(1, t.Border).Radius(16).Clip().
		Cursor(ui.CursorPointer).Transition(ui.ElementTransition{Duration: 150 * time.Millisecond})
	if !t.Dark {
		card = card.Shadow(0, 6, 18, -8, ui.Hex("#000000").Alpha(0.09))
	}
	if card.Hovered() {
		card.BorderColor(t.Text.Alpha(0.16))
	}
	if a.isSelectedItem(it.ID) {
		card.BorderColor(t.Accent)
	}
	actionClicked := false
	card.Children(func() {
		// Grow keeps the text flush left; MinWidth(0) lets the column shrink to
		// the card, so a long unbroken run such as a URL wraps instead of
		// widening the card past its grid cell.
		ui.Column(c).Grow(1).MinWidth(0).Padding(16, 17).Gap(9).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				dot := t.Accent.Alpha(0)
				if it.ReadStatus == 0 {
					dot = t.Accent
				}
				// The dot keeps its room when read, so sources line up
				// across the cards of a row.
				ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
				ui.Text(c, shortSourceLabel(it)).FontSize(10.5).FontWeight(600).TextColor(t.Accent).LetterSpacing(0.2).Grow(1).MinWidth(0).MaxLines(1)
				ui.Text(c, timeAgo(itemTime(it))).FontSize(10.5).TextColor(textFaint(c))
				star := ui.ButtonBase(c).Children(func() {
					ui.Icon(c, starIcon(c, it.Starred == 1)).Size(13, 13)
				}).Label(tr("Star")).Padding(1, 4).Radius(6).TextColor(textFaint(c))
				if star.Hovered() {
					star.Background(t.SurfaceHover)
				}
				if it.Starred == 1 {
					star.TextColor(ui.Hex("#e5a83b"))
				}
				if star.Clicked() {
					actionClicked = true
					a.toggleStar(it)
				}
			})
			ui.Text(c, orDefault(it.Title, tr("Untitled"))).FontSize(15).FontWeight(600).TextColor(titleColor).MaxLines(2).LineHeight(1.42).LetterSpacing(-0.2)
			if s := cleanSummary(it.DisplaySummary()); s != "" {
				ui.Text(c, truncate(s, 150)).FontSize(12.5).TextColor(textSoft(c)).MaxLines(2).LineHeight(1.6)
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if strings.Contains(it.RuleFlags, "vip") {
					accentChip(c, "VIP")
				}
				if it.AICategory != "" {
					accentChip(c, categoryDisplay(it.AICategory))
				} else if it.Category != "" && it.Category != "article" {
					softChip(c, categoryLabel(it.Category))
				}
				if it.ContentTypeLabel() != "" {
					softChip(c, it.ContentTypeLabel())
				}
				if file, _ := itemPDF(it); file != "" {
					softChip(c, "PDF")
				}
				ui.Spacer(c).Grow(1)
				if a.itemQuickActions(c, it) {
					actionClicked = true
				}
				if it.QualityScore > 0 {
					scoreMark(c, it.QualityScore)
				}
			})
		})
	})
	if card.Clicked() && !actionClicked {
		a.openReader(it)
	}
}

func (a *App) itemRow(c *ui.Context, it Item) {
	t := c.Theme()
	bg := t.Surface
	if it.ReadStatus == 1 {
		bg = t.Surface.Mix(t.Background, 0.45)
	}
	row := ui.ButtonBase(c).Padding(0).Background(bg).Cursor(ui.CursorPointer).
		Transition(ui.ElementTransition{Duration: 150 * time.Millisecond})
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	if a.isSelectedItem(it.ID) {
		row.Background(t.Accent.Alpha(0.08))
	}
	actionClicked := false
	row.Children(func() {
		// Grow keeps the content flush left: a button centers its children, so
		// without it rows sized by their text are indented differently.
		ui.Row(c).Grow(1).Padding(12, 16).Gap(13).AlignItems(ui.Center).Children(func() {
			itemMonogram(c, sourceLabel(it), 38)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					dot := t.Accent.Alpha(0)
					if it.ReadStatus == 0 {
						dot = t.Accent
					}
					ui.Box(c).Size(5, 5).Radius(3).Background(dot)
					ui.Text(c, shortSourceLabel(it)).FontSize(10.5).TextColor(t.Accent).FontWeight(600).LetterSpacing(0.2).MaxLines(1)
					if it.AICategory != "" {
						ui.Text(c, "· "+categoryDisplay(it.AICategory)).FontSize(10.5).TextColor(textSoft(c)).MaxLines(1)
					}
					if file, _ := itemPDF(it); file != "" {
						ui.Text(c, "· PDF").FontSize(10.5).TextColor(t.Accent).FontWeight(600).MaxLines(1)
					}
				})
				ui.Text(c, orDefault(it.Title, tr("Untitled"))).FontSize(13.5).FontWeight(600).MaxLines(1).LetterSpacing(-0.1)
				if s := cleanSummary(it.DisplaySummary()); s != "" {
					ui.Text(c, truncate(s, 140)).FontSize(12).TextColor(textSoft(c)).MaxLines(1)
				}
			})
			ui.Column(c).Gap(4).AlignItems(ui.End).Shrink(0).Children(func() {
				ui.Text(c, formatDate(itemTime(it))).FontSize(10.5).TextColor(textFaint(c))
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if a.itemQuickActions(c, it) {
						actionClicked = true
					}
					if it.QualityScore > 0 {
						scoreMark(c, it.QualityScore)
					}
				})
			})
			star := ui.ButtonBase(c).Children(func() {
				ui.Icon(c, starIcon(c, it.Starred == 1)).Size(13, 13)
			}).Label(tr("Star")).Padding(3, 5).Radius(6).TextColor(textFaint(c))
			if star.Hovered() {
				star.Background(t.SurfacePressed)
			}
			if it.Starred == 1 {
				star.TextColor(ui.Hex("#e5a83b"))
			}
			if star.Clicked() {
				actionClicked = true
				a.toggleStar(it)
			}
		})
	})
	if row.Clicked() && !actionClicked {
		a.openReader(it)
	}
}

func (a *App) loadMoreRow(c *ui.Context, view string) {
	if a.viewCursors[view] == "" {
		return
	}
	ui.Row(c).AlignItems(ui.Center).Padding(4, 0, 12, 0).Children(func() {
		quietButtonDisabled(c, tr("Load more"), a.listRequests[view].busy).FontSize(12).OnClick(func() { a.loadMore(view) })
	})
}

func itemTime(it Item) time.Time {
	if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
		return *it.PublishedAt
	}
	return it.FetchedAt
}

func orDefault(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func (it Item) ContentTypeLabel() string {
	switch it.Category {
	case "podcast":
		return tr("Podcast")
	case "youtube":
		return tr("Video")
	case "tweet":
		return tr("Tweet")
	}
	return ""
}

// categoryLabel is the human label for an item's stored category.
func categoryLabel(cat string) string {
	switch cat {
	case "article":
		return tr("Article")
	case "news":
		return tr("News")
	case "podcast":
		return tr("Podcast")
	case "youtube":
		return tr("Video")
	case "tweet":
		return tr("Tweet")
	}
	return cat
}
