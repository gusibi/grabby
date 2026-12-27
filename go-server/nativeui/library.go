package nativeui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// libraryStats is the archive at a glance. It is global, not filtered, so it
// sits above the results rather than inside them.
func (a *App) libraryStats() {
	connected := "—"
	if n := a.onlineBrowserCount(); n > 0 {
		connected = fmt.Sprint(n)
	}
	statsBar(
		statItem{Value: formatCount(a.stats.TotalCount), Label: tr("Archived")},
		statItem{Value: formatCount(a.stats.UnreadCount), Label: tr("Unread")},
		statItem{Value: formatCount(a.stats.StarredCount), Label: tr("Starred")},
		statItem{Value: connected, Label: tr("Browsers")},
	)
}

func (a *App) library(view string) ui.Element {
	return ui.Column().Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Padding(20, 30, 12, 30), style.Gap(12), style.NoShrink(true)).Children(func() {
			a.errorBanner()
			a.searchBar(view)
			a.filter(view)
			a.contentTypeRow(view)
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				quietButton(map[bool]string{true: tr("Grouped"), false: tr("Group stories")}[a.clusterStories]).Style(style.FontSize(11.5)).OnClick(a.action(func() {
					a.clusterStories = !a.clusterStories
				}))
				if view == "library" {
					quietButton(tr("Save channel")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
						a.openSaveFeedDialog(view)
					}))
				}
				if view == "subscriptions" {
					quietButton(tr("Fetch log")).Style(style.FontSize(11.5)).Tooltip(tr("See what each fetch grabbed, saved, kept, or filtered out")).OnClick(a.action(func() {
						a.openSubscriptionFetchLog()
					}))
				}
				quietButton(tr("Mark all read")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
					a.markAllRead(view)
				}))
			})
		})
		ui.ScrollView().TrackScroll(a.scrollState("page:" + view)).Style(style.Grow(1)).Children(func() {
			ui.Column().Style(style.Padding(0, 30, 32, 30), style.Gap(16)).Children(func() {
				if view == "library" {
					a.libraryStats()
				}
				items := a.currentItems()
				if len(items) == 0 {
					switch {
					case a.listRequests[view].busy:
						ui.Text(tr("Loading…")).Style(style.TextColor(textSoft()))
					case view == "subscriptions":
						emptyState(tr("No matching items"), tr("New items from this selection will appear here."))
					default:
						emptyState(tr("No matching items"), tr("Try another source or type, or clear the filters."))
					}
					return
				}
				a.feedPanel(items)
				a.loadMoreRow(view)
			})
		})
	})
}

// contentTypeRow filters a feed by subscription source, content type and source
// category. Today and the library keep independent filters, so the row reads
// whichever view asks for it.
func (a *App) contentTypeRow(view string) {
	f := a.filters[view]
	if f == nil {
		return
	}
	allTypes := []struct{ id, label string }{
		{"", tr("All types")}, {"article", tr("Article")}, {"podcast", tr("Podcast")}, {"youtube", tr("Video")}, {"tweet", tr("Tweet")},
	}
	// Only show type pills that match content actually in the library, plus the
	// active filter so a selected pill never vanishes beneath the user.
	types := allTypes[:1]
	for _, ty := range allTypes[1:] {
		if a.stats.Categories[ty.id] > 0 || f.ContentType == ty.id {
			types = append(types, ty)
		}
	}
	sourceLabels, sourceIDs := a.sourceFilterOptions(f.SourceID)
	ui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
		if view != "subscriptions" && len(sourceLabels) > 1 {
			ui.Text(tr("Source")).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.LetterSpacing(0.3), style.Padding(0, 5, 0, 3))
			idx := 0
			for i, id := range sourceIDs {
				if id == f.SourceID {
					idx = i
					break
				}
			}
			selected := sourceLabels[idx]
			selectInput(&selected, sourceLabels).Style(style.MaxWidth(240)).OnChange(a.action(func() {
				f.SourceID = sourceIDs[typeIdxFor(selected, sourceLabels)]
				a.reloadItems(view)
			}))
			verticalDivider().Style(style.Height(14))
		}
		if len(types) > 1 {
			ui.Text(tr("Type")).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.LetterSpacing(0.3), style.Padding(0, 5, 0, 3))
			for _, ty := range types {
				ty := ty
				on := f.ContentType == ty.id
				pill(ty.label, on).OnClick(a.action(func() {
					if f.ContentType != ty.id {
						f.ContentType = ty.id
						a.reloadItems(view)
					}
				}))
			}
		}
		if view != "subscriptions" && len(a.stats.SourceCategories) > 0 {
			verticalDivider().Style(style.Height(14))
			ui.Text(tr("Topic")).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.LetterSpacing(0.3), style.Padding(0, 8, 0, 3))
			for _, name := range a.stats.SourceCategories {
				if name == "" {
					continue
				}
				name := name
				on := f.SourceCategory == name
				pill(categoryDisplay(name), on).OnClick(a.action(func() {
					if f.SourceCategory == name {
						f.SourceCategory = ""
					} else {
						f.SourceCategory = name
					}
					a.reloadItems(view)
				}))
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

func (a *App) feedGrid(items []Item, cols int) {
	ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(16)).Children(func() {
		for _, it := range items {
			a.itemCard(it)
		}
	})
}

// feedPanel draws the feed in the chosen layout. The layout that leaves
// drifts down as it fades while the one that arrives rises into place, so
// the card/list switch reads as one surface changing rather than a jump
// cut. The Transition keeps the fade but drops the drift when the desktop
// asks for less motion.
func (a *App) feedPanel(items []Item) {
	if a.clusterStories {
		clusters := clusterFeedItems(items)
		flatPanel(func() {
			for i, cl := range clusters {
				cluster := cl
				if i > 0 {
					ui.Divider()
				}
				a.itemRow(cluster.Primary)
				if len(cluster.Related) > 0 {
					if a.expandedClusters == nil {
						a.expandedClusters = map[int64]bool{}
					}
					expanded := a.expandedClusters[cluster.Primary.ID]
					ui.Row().Style(style.Padding(4, 16, 8, 66), style.Gap(8), style.Align(style.Center)).Children(func() {
						label := fmt.Sprintf(trn(len(cluster.Related), "+%d related perspective", "+%d related perspectives"), len(cluster.Related))
						if expanded {
							label = tr("Hide related")
						}
						quietButton(label).Style(style.FontSize(11)).OnClick(a.action(func() {
							a.expandedClusters[cluster.Primary.ID] = !expanded
						}))
					})
					if expanded {
						for _, rel := range cluster.Related {
							r := rel
							ui.Row().Style(style.Padding(6, 16, 6, 66), style.Gap(8), style.Align(style.Center)).Children(func() {
								softChip(shortSourceLabel(r))
								btn := ui.ButtonBase().Style(style.Grow(1), style.MinWidth(0), style.Padding(0), style.Cursor(style.CursorPointer)).Children(func() {
									ui.Text(orDefault(r.Title, tr("Untitled"))).Style(style.FontSize(12), style.TextColor(textSoft()), style.MaxLines(1))
								})
								if a.isSelectedItem(r.ID) {
									btn.Style(style.Background(style.Palette.Accent.Alpha(0.08)))
								}
								btn.OnClick(a.action(func() {
									a.openReader(r)
								}))
							})
						}
					}
				}
			}
		})
		return
	}
	// Switching grid/list is a change of content inside the same page: a
	// short fade is enough. Ordinary data refreshes keep the panel still so
	// clicking a quick action never replays an entrance over the whole feed.
	switching := a.feedLayoutSeen && a.shownFeedLayout != a.layout
	a.feedLayoutSeen = true
	a.shownFeedLayout = a.layout
	panel := ui.Column().Style(style.Grow(1))
	if switching {
		panel.Style(
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPage, Ease: easeMicro}, Opacity: true}),
			style.Enter(style.Opacity(0)),
		)
	}
	panel.Children(func() {
		if a.layout == 1 {
			flatPanel(func() {
				for i, it := range items {
					if i > 0 {
						ui.Divider()
					}
					a.itemRow(it)
				}
			})
			return
		}
		a.feedGrid(items, a.cardColumns())
	})
}

func (a *App) itemCard(it Item) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	bg := style.Palette.Surface
	if it.ReadStatus == 1 {
		bg = t.Surface.Mix(t.Background, 0.45)
	}
	titleColor := style.Palette.Text
	if it.ReadStatus == 1 {
		titleColor = style.Palette.TextMuted
	}
	reading := a.reader.Open && a.reader.Item != nil && a.reader.Item.ID == it.ID
	selected := a.isSelectedItem(it.ID)
	card := ui.ButtonBase().Style(style.Padding(0), style.Background(bg), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(16), style.Overflow(style.Clip), style.Cursor(style.CursorPointer), ui.Animate(microTransition()))
	if !t.Dark {
		card = card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: -8, Color: style.Hex("#000000").Alpha(0.09)}))
	}
	// Three states, from loud to quiet: the card the reader is showing gets an
	// accent face, a heavier border and a tinted shadow; the keyboard cursor
	// gets only the accent border; everything else shows it on hover.
	switch {
	case reading:
		tint, hoverTint := float32(0.06), float32(0.09)
		if t.Dark {
			tint, hoverTint = 0.13, 0.18
		}
		card.Style(style.Background(style.Palette.Accent.Alpha(tint)),
			style.BorderWidth(2),
			style.BorderColor(style.Palette.Accent),
			style.Hover(style.Background(style.Palette.Accent.Alpha(hoverTint)), style.BorderColor(style.Palette.Accent)))
		if !t.Dark {
			card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 24, Spread: -10, Color: style.Palette.Accent.Alpha(0.32)}))
		}
	case selected:
		card.Style(style.BorderWidth(1.5), style.BorderColor(style.Palette.Accent.Alpha(0.7)),
			style.Hover(style.BorderColor(style.Palette.Accent)))
	default:
		card.Style(style.Hover(style.BorderColor(style.Palette.Text.Alpha(0.16))))
	}

	card.Children(func() {
		// Grow keeps the text flush left; MinWidth(0) lets the column shrink to
		// the card, so a long unbroken run such as a URL wraps instead of
		// widening the card past its grid cell.
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(16, 17), style.Gap(9), style.AlignSelf(style.Stretch)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(9)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					dot := style.Palette.Accent.Alpha(0)
					if it.ReadStatus == 0 {
						dot = style.Palette.Accent
					}
					// The dot keeps its room when read, so sources line up
					// across the cards of a row.
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
					ui.Text(shortSourceLabel(it)).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(style.Palette.Accent), style.LetterSpacing(0.2), style.Grow(1), style.MinWidth(0), style.MaxLines(1))
					ui.Text(timeAgo(itemTime(it))).Style(style.FontSize(10.5), style.TextColor(textFaint()))
				})
				ui.Text(orDefault(it.Title, tr("Untitled"))).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(titleColor), style.MaxLines(2), style.LineHeight(1.42), style.LetterSpacing(-0.2))
				if s := cleanSummary(it.DisplaySummary()); s != "" {
					ui.Text(truncate(s, 150)).Style(style.FontSize(12.5), style.TextColor(textSoft()), style.MaxLines(2), style.LineHeight(1.6))
				}
			})
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
					if strings.Contains(it.RuleFlags, "vip") {
						accentChip("VIP")
					}
					if it.AICategory != "" {
						accentChip(categoryDisplay(it.AICategory))
					} else if it.Category != "" && it.Category != "article" {
						softChip(categoryLabel(it.Category))
					}
					if it.ContentTypeLabel() != "" {
						softChip(it.ContentTypeLabel())
					}
					if file, _ := itemPDF(it); file != "" {
						softChip("PDF")
					}
					if it.QualityScore > 0 {
						scoreMark(it.QualityScore)
					}
				})
				a.itemQuickActions(it)
			})
		})
	})
	card.OnClick(a.action(func() {

		a.openReader(it)
	}))
}

func (a *App) itemRow(it Item) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	bg := style.Palette.Surface
	if it.ReadStatus == 1 {
		bg = t.Surface.Mix(t.Background, 0.45)
	}
	reading := a.reader.Open && a.reader.Item != nil && a.reader.Item.ID == it.ID
	selected := a.isSelectedItem(it.ID)
	row := ui.ButtonBase().Style(style.Padding(0), style.Background(bg), style.Cursor(style.CursorPointer), ui.Animate(microTransition()))
	// The selected row keeps an accent bar and a tinted face; the bar is an
	// inset shadow so selecting a row does not shift its text sideways.
	if selected {
		tint, hoverTint, bar := float32(0.07), float32(0.11), float32(2)
		if t.Dark {
			tint, hoverTint = 0.14, 0.2
		}
		if reading {
			tint, hoverTint, bar = 0.1, 0.15, 3
			if t.Dark {
				tint, hoverTint = 0.2, 0.27
			}
		}
		row.Style(style.Background(style.Palette.Accent.Alpha(tint)),
			style.Hover(style.Background(style.Palette.Accent.Alpha(hoverTint))),
			style.Shadow(style.BoxShadow{X: bar, Color: style.Palette.Accent, Inset: true}))
	} else {
		row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}

	row.Children(func() {
		// Grow keeps the content flush left: a button centers its children, so
		// without it rows sized by their text are indented differently.
		ui.Row().Style(style.Grow(1), style.Padding(12, 16), style.Gap(13), style.Align(style.Center)).Children(func() {
			itemMonogram(sourceLabel(it), 38)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					dot := style.Palette.Accent.Alpha(0)
					if it.ReadStatus == 0 {
						dot = style.Palette.Accent
					}
					ui.Box().Style(style.Width(5), style.Height(5), style.Radius(3), style.Background(dot))
					ui.Text(shortSourceLabel(it)).Style(style.FontSize(10.5), style.TextColor(style.Palette.Accent), style.FontWeight(600), style.LetterSpacing(0.2), style.MaxLines(1))
					if it.AICategory != "" {
						ui.Text("· "+categoryDisplay(it.AICategory)).Style(style.FontSize(10.5), style.TextColor(textSoft()), style.MaxLines(1))
					}
					if file, _ := itemPDF(it); file != "" {
						ui.Text("· PDF").Style(style.FontSize(10.5), style.TextColor(style.Palette.Accent), style.FontWeight(600), style.MaxLines(1))
					}
				})
				ui.Text(orDefault(it.Title, tr("Untitled"))).Style(style.FontSize(13.5), style.FontWeight(600), style.MaxLines(1), style.LetterSpacing(-0.1))
				if s := cleanSummary(it.DisplaySummary()); s != "" {
					ui.Text(truncate(s, 140)).Style(style.FontSize(12), style.TextColor(textSoft()), style.MaxLines(1))
				}
			})
			ui.Column().Style(style.Gap(1), style.Align(style.End), style.NoShrink(true)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					if it.QualityScore > 0 {
						scoreMark(it.QualityScore)
					}
					ui.Text(formatDate(itemTime(it))).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.Padding(0, 4))
				})
				a.itemQuickActions(it)
			})
		})
	})
	row.OnClick(a.action(func() {

		a.openReader(it)
	}))
}

func (a *App) loadMoreRow(view string) {
	if a.viewCursors[view] == "" {
		return
	}
	ui.Row().Style(style.Align(style.Center), style.Padding(4, 0, 12, 0)).Children(func() {
		quietButtonDisabled(tr("Load more"), a.listRequests[view].busy).Style(style.FontSize(12)).OnClick(a.action(func() { a.loadMore(view) }))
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
