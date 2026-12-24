package nativeui

import (
	"fmt"
	"slices"
	"strings"

	"go-server/internal/config"
	"go-server/internal/domain/item"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type subscriptionGroup struct {
	name    string
	sources []Source
	unread  int
}

func subscriptionGroups(sources []Source, unread map[string]int) []subscriptionGroup {
	groups := []subscriptionGroup{}
	index := make(map[string]int)
	for _, source := range sources {
		i, found := index[source.Category]
		if !found {
			i = len(groups)
			index[source.Category] = i
			groups = append(groups, subscriptionGroup{name: source.Category})
		}
		groups[i].sources = append(groups[i].sources, source)
		groups[i].unread += unread[source.ID]
	}
	slices.SortFunc(groups, func(a, b subscriptionGroup) int {
		switch {
		case a.name == "" && b.name != "":
			return 1
		case b.name == "" && a.name != "":
			return -1
		}
		return compareSidebarNames(a.name, b.name)
	})
	for _, group := range groups {
		slices.SortFunc(group.sources, func(a, b Source) int {
			if order := compareSidebarNames(a.Name, b.Name); order != 0 {
				return order
			}
			return strings.Compare(a.ID, b.ID)
		})
	}
	return groups
}

func compareSidebarNames(a, b string) int {
	if order := strings.Compare(strings.ToLower(a), strings.ToLower(b)); order != 0 {
		return order
	}
	return strings.Compare(a, b)
}

func subscriptionGroupTitle(name string) string {
	if name == "" {
		return tr("Ungrouped")
	}
	return categoryDisplay(name)
}

func (a *App) sidebarSubscriptions() {
	unread := make(map[string]int, len(a.stats.SourceCounts))
	for _, count := range a.stats.SourceCounts {
		unread[count.ID] = count.Unread
	}
	groups := subscriptionGroups(a.sources, unread)
	totalUnread := 0
	for _, group := range groups {
		totalUnread += group.unread
	}
	filter := a.filters["subscriptions"]
	reading := a.view == "subscriptions"
	ui.Column().Style(s.Gap(1)).Children(func() {
		ui.Row().Style(s.Padding(12, 8, 3, 11), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(tr("Subscriptions")).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(textFaint()), s.LetterSpacing(0.6), s.Grow(1))
			quietButton(tr("Manage")).Label(tr("Manage subscriptions")).Tooltip(tr("Manage subscriptions")).
				Style(s.FontSize(11), s.Padding(3, 5)).
				OnClick(a.action(func() { a.navigate("sources") }))
		})
		a.sidebarRow(iconInbox, tr("All subscriptions"), countLabel(totalUnread),
			reading && filter.Group == nil && filter.SourceID == "", 9,
			func() { a.openSubscription(nil, "") })
		if a.sources != nil && len(groups) == 0 {
			ui.Text(tr("No subscriptions yet")).Style(s.Padding(4, 10), s.FontSize(11.5), s.TextColor(textFaint()))
		}
		for _, group := range groups {
			label := subscriptionGroupTitle(group.name)
			expanded := a.expandedSubscriptionGroups[group.name]
			selected := reading && filter.Group != nil && *filter.Group == group.name
			ui.Row().Style(s.Align(s.Center), s.MinWidth(0)).Children(func() {
				icon, action := iconChevronR, tr("Expand %s", label)
				if expanded {
					icon, action = iconChevronD, tr("Collapse %s", label)
				}
				button := ui.ButtonBase().Label(action).Tooltip(action).
					Style(s.Width(23), s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
						s.Radius(6), s.TextColor(textSoft()), s.Hover(s.Background(navActive())))
				button.Children(func() { ui.Icon(icon).Style(s.Width(12), s.Height(12)) })
				button.OnClick(a.action(func() { a.toggleSubscriptionGroup(group.name) }))
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					a.sidebarRow(iconFolder, label, countLabel(group.unread), selected, 4,
						func() { a.openSubscription(&group.name, "") })
				})
			})
			if expanded {
				for _, source := range group.sources {
					a.sidebarRow(iconRSS, source.Name, countLabel(unread[source.ID]),
						reading && filter.SourceID == source.ID, 39,
						func() { a.openSubscription(nil, source.ID) })
				}
			}
		}
	})
}

func (a *App) sidebarTools() {
	ui.Column().Style(s.Padding(6, 12, 7, 12), s.Gap(1)).Children(func() {
		label := func() string {
			a.viewRevision.Get()
			a.applyLanguage()
			return tr("Tools")
		}
		row := ui.ButtonBase().Style(
			s.Height(30), s.Padding(0, 9), s.Radius(7), s.NoShrink(true), s.Cursor(s.CursorPointer),
			ui.Animate(navTransition()),
			s.Hover(s.Background(navActive())),
		)
		row.Label(label).Tooltip(label).OnClick(a.action(func() {
			a.showSidebarTools = !a.showSidebarTools
		}))
		row.Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(9)).Children(func() {
				ui.Icon(iconChevronR).Style(
					s.Width(15), s.Height(15), s.TextColor(s.Palette.Text.Alpha(0.62)),
					s.Rotate(func() float32 {
						a.viewRevision.Get()
						if a.showSidebarTools {
							return 90
						}
						return 0
					}),
					ui.Animate(controlTransition()),
				)
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
			})
		})
		ui.Dynamic(func() {
			a.viewRevision.Get()
			a.sidebarRevision.Get()
			a.applyLanguage()
			if a.showSidebarTools {
				for _, entry := range []struct {
					view, msg string
					icon      *ui.SVG
				}{
					{"news", "Capture", iconNews},
					{"ai", "AI Analysis", iconAI},
					{"apihub", "API Access", iconAPI},
				} {
					a.sidebarRow(entry.icon, tr(entry.msg), "", a.view == entry.view, 24,
						func() { a.navigate(entry.view) })
				}
			}
		})
		a.navItemLive("settings", iconSettings, "Settings", nil, 9)
		ui.Dynamic(func() {
			a.viewRevision.Get()
			a.sidebarRevision.Get()
			a.applyLanguage()
			a.sidebarBrowserStatus()
		})
	})
}

func (a *App) sidebarBrowserStatus() {
	label := tr("No extension connected")
	dot := s.Palette.TextMuted
	switch {
	case a.browserRefresh.failed:
		label = tr("Browser status unavailable")
	case a.onlineBrowserCount() > 0:
		online := a.onlineBrowserCount()
		label = fmt.Sprintf(trn(online, "%d browser online", "%d browsers online"), online)
		dot = s.Palette.Success
	case a.browserConnected():
		label = tr("Extension connected")
		dot = s.Palette.Success
	}

	button := ui.ButtonBase().Label(tr("Browsers")).Tooltip(tr("Browsers")).
		Style(s.Height(27), s.Padding(0, 9), s.Radius(7), s.Hover(s.Background(navActive())), ui.Animate(navTransition()))
	if a.view == "devices" {
		button.Style(s.Background(navActive()))
	}
	button.OnClick(a.action(func() { a.navigate("devices") }))
	button.Children(func() {
		ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(dot))
			ui.Text(label).Style(s.FontSize(11), s.TextColor(textSoft()), s.Grow(1), s.MaxLines(1))
		})
	})
}

func (a *App) toggleSubscriptionGroup(name string) {
	if a.expandedSubscriptionGroups == nil {
		a.expandedSubscriptionGroups = make(map[string]bool)
	}
	if a.expandedSubscriptionGroups[name] {
		delete(a.expandedSubscriptionGroups, name)
	} else {
		a.expandedSubscriptionGroups[name] = true
	}
	if a.win == nil {
		return
	}
	groups := make([]string, 0, len(a.expandedSubscriptionGroups))
	for group := range a.expandedSubscriptionGroups {
		groups = append(groups, group)
	}
	slices.Sort(groups)
	a.saveDesktopPrefs(func(cfg *config.DesktopSettings) {
		cfg.ExpandedSubscriptionGroups = groups
	})
}

func (a *App) subscriptionTitle() string {
	filter := a.filters["subscriptions"]
	switch {
	case filter.SourceID != "":
		for _, source := range a.sources {
			if source.ID == filter.SourceID {
				return source.Name
			}
		}
		return a.sourceDisplayName(filter.SourceID)
	case filter.Group != nil:
		return subscriptionGroupTitle(*filter.Group)
	default:
		return tr("All subscriptions")
	}
}

func (a *App) openSubscription(group *string, sourceID string) {
	const view = "subscriptions"
	f := newFilter()
	f.SubscriptionScope = item.SubscriptionScope{Only: true, Group: group}
	f.SourceID = sourceID
	a.filters[view] = f
	sameView := a.view == view
	a.navigate(view)
	if a.cancelSearch != nil {
		a.cancelSearch()
		a.cancelSearch = nil
	}
	a.selectedItemID = 0
	a.reader.Open = false
	a.chat.Open = false
	a.listErr = ""
	a.viewItems[view] = []Item{}
	a.viewCursors[view] = ""
	a.scrollState("page:"+view).ScrollTo(0, 0)
	if sameView {
		a.reloadItems(view)
	} else {
		a.ensureData()
	}
}
