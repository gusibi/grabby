package nativeui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// today is the focused daily front page:
//   - Tab 0 ("Today's picks", default): shows today's curated AI digest
//     expanded directly on screen, or falls back to today's VIP/high-score
//     picks (and then today's items) when the digest hasn't been generated yet.
//   - Tab 1 ("All today"): the complete today stream with search, filters,
//     story grouping, save-as-channel, and mark-all-read.
func (a *App) today() ui.Element {
	return ui.ScrollView().TrackScroll(a.scrollState("page:today")).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Padding(24, 30), style.Gap(18)).Children(func() {
			a.errorBanner()
			a.unhealthySourcesBanner()

			items := a.currentItems()
			totalToday := a.stats.TodayCount
			if totalToday == 0 && len(items) > 0 {
				totalToday = len(items)
			}

			// Single clean header strip: segmented mode toggle on the left,
			// one contextual action on the right.
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				allLabel := tr("All today")
				if totalToday > 0 {
					allLabel = fmt.Sprintf(tr("All today (%s)"), formatCount(totalToday))
				}
				segmentedInput(&a.todayTab, tr("Today's picks"), allLabel).OnChange(a.action(a.invalidateView))
				ui.Spacer().Style(style.Grow(1))

				if a.todayTab == 0 {
					if a.dailyBusy {
						ui.Spinner()
					}
					if a.todayDaily != nil && a.todayDaily.ReportDate == time.Now().Format("2006-01-02") {
						r := a.todayDaily
						quietButton(tr("Regenerate")).Style(style.FontSize(12)).OnClick(a.action(func() {
							a.generateReport(r.ReportDate, r.ReportType)
						}))
					} else {
						todayDate := time.Now().Format("2006-01-02")
						primaryButton(tr("Generate picks"), a.dailyBusy).OnClick(a.action(func() {
							a.generateReport(todayDate, "daily")
						}))
					}
				} else {
					quietButton(map[bool]string{true: tr("Grouped"), false: tr("Group stories")}[a.clusterStories]).Style(style.FontSize(12)).OnClick(a.action(func() {
						a.clusterStories = !a.clusterStories
					}))
					quietButton(tr("Save channel")).Style(style.FontSize(12)).OnClick(a.action(func() {
						a.openSaveFeedDialog("today")
					}))
					quietButton(tr("Mark all read")).Style(style.FontSize(12)).OnClick(a.action(func() {
						a.markAllRead("today")
					}))
				}
			})

			if a.todayTab == 0 {
				a.todayPicksView(items)
				return
			}
			a.todayAllView(items)
		})
	})
}

func (a *App) todayPicksView(allTodayItems []Item) {
	if a.todayDaily != nil && a.todayDaily.ReportDate == time.Now().Format("2006-01-02") {
		a.todayInlineDigest(a.todayDaily)
		return
	}

	// Digest not yet generated: show a quiet one-line notice and immediately
	// surface today's high-score / VIP picks (falling back to today's items).
	ui.Row().Style(style.Padding(10, 14), style.Gap(10), style.Align(style.Center), style.Radius(10), style.Background(bgSubtle())).Children(func() {
		ui.Text(tr("Today's AI digest is not generated yet. Showing today's recommended picks below.")).
			Style(style.FontSize(12.5), style.TextColor(textSoft()), style.Grow(1))
		quietButton(tr("All today")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
			a.todayTab = 1
		}))
	})

	picks := a.todayPicks
	if len(picks) == 0 {
		picks = allTodayItems
	}
	if len(picks) == 0 {
		emptyState(tr("Nothing for today yet"), tr("New items from your subscribed sources will appear here automatically."))
		return
	}
	a.feedPanel(picks)
}

func (a *App) todayAllView(items []Item) {
	a.searchBar("today")
	a.filter("today")
	a.contentTypeRow("today")

	if len(items) == 0 {
		emptyState(tr("Nothing for today yet"), tr("Try another type or source, or clear the filters. Everything from today is also in the library."))
		return
	}
	a.feedPanel(items)
	a.loadMoreRow("today")
}

// todayInlineDigest renders today's generated digest as a clean, left-aligned
// editorial article constrained to a comfortable reading measure.
func (a *App) todayInlineDigest(d *DailyReport) {
	title := d.Title
	if title == "" {
		title = tr("Grabby Digest")
	}

	ui.Column().Style(style.MaxWidth(780), style.Gap(22), style.Padding(4, 0, 28, 0)).Children(func() {
		// Article masthead: bold left-aligned title + subtle metadata line.
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.Text(title).Style(style.FontSize(26), style.FontWeight(700), style.LetterSpacing(-0.5), style.LineHeight(1.28))
			meta := joinNonEmpty(
				reportTypeLabel(d.ReportType),
				d.ReportDate,
				fmt.Sprintf(trn(d.TotalItems, "%d scanned", "%d scanned"), d.TotalItems),
				fmt.Sprintf(trn(d.QualityItems, "%d highlights", "%d highlights"), d.QualityItems),
			)
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Text(meta).Style(style.FontSize(12.5), style.TextColor(textSoft()), style.Grow(1))
				quietButton(tr("Digest archive")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
					a.openDaily(d.ReportDate, d.ReportType)
				}))
			})
		})

		ui.Divider()

		if d.Format != "json" {
			markdown.View(d.Content, nil)
			return
		}

		var doc dailyDoc
		if err := json.Unmarshal([]byte(d.Content), &doc); err != nil || len(doc.Sections) == 0 {
			markdown.View(d.Content, nil)
			return
		}

		// Editorial overview / lead paragraph when present.
		if ov := strings.TrimSpace(doc.Overview); ov != "" {
			ui.Row().Style(style.Padding(12, 16), style.Radius(8), style.Background(bgSubtle()), style.BorderColor(style.Palette.
				Accent), style.BorderWidth(0, 0, 0, 3)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					ui.Text(tr("Today's overview")).Style(style.FontSize(12), style.FontWeight(650), style.TextColor(style.Palette.Accent))
					ui.Text(ov).Style(style.FontSize(14), style.TextColor(style.Palette.Text), style.LineHeight(1.7))
				})
			})
		}

		// Order sections: headline first, skip dashboard stats, then alphabetical.
		keys := make([]string, 0, len(doc.Sections))
		for k, sec := range doc.Sections {
			if k == "dashboard" || len(sec.Items) == 0 {
				continue
			}
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i] == "headline" {
				return true
			}
			if keys[j] == "headline" {
				return false
			}
			return keys[i] < keys[j]
		})

		for _, key := range keys {
			sec := doc.Sections[key]
			isHeadline := key == "headline"

			ui.Column().Style(style.Gap(4), style.Padding(6, 0, 0, 0)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(0, 0, 8, 0)).Children(func() {
					ui.Text(orDefault(sec.Title, key)).Style(style.FontSize(17.5), style.FontWeight(700), style.LetterSpacing(-0.3), style.Grow(1))
					ui.Textf("%d", len(sec.Items)).Style(style.FontSize(12), style.TextColor(textFaint()))
				})
				ui.Divider()

				for idx, it := range sec.Items {
					itemKey := fmt.Sprintf("%s:%d", key, idx)
					if idx > 0 {
						ui.Divider()
					}
					a.todayDigestRow(itemKey, idx+1, it, isHeadline)
				}
			})
		}
	})
}

func (a *App) todayDigestRow(key string, num int, it dailyDocItem, isHeadline bool) {
	if a.todayExpanded == nil {
		a.todayExpanded = map[string]bool{}
	}
	// Default to expanded for all items so the page reads smoothly like an article;
	// clicking the title still collapses/expands when scanning quickly.
	expanded, hasToggle := a.todayExpanded[key]
	if !hasToggle {
		expanded = true
	}

	matchedItem := a.findLocalItemByURL(it.Link)

	ui.Column().Style(style.Padding(14, 0), style.Gap(8)).Children(func() {
		// Strictly left-aligned article subheading (Grow(1) prevents ButtonBase centering).
		titleBtn := ui.ButtonBase().Style(style.Padding(0), style.Cursor(style.CursorPointer)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Start)).Children(func() {
				titleSize := float32(15.5)
				if isHeadline {
					titleSize = 17
				}
				ui.Textf("%d. %s", num, it.Title).
					Style(style.FontSize(titleSize), style.FontWeight(650), style.LineHeight(1.42), style.LetterSpacing(-0.2), style.Grow(1), style.MinWidth(0))
				if it.Score != "" {
					ui.Text(it.Score).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Accent), style.NoShrink(true))
				}
			})
		})
		titleBtn.OnClick(a.action(func() {
			a.todayExpanded[key] = !expanded
		}))

		if it.Source != "" {
			ui.Text(it.Source).Style(style.FontSize(12), style.TextColor(textFaint()))
		}

		if expanded {
			if strings.TrimSpace(it.Summary) != "" {
				ui.Text(it.Summary).Style(style.FontSize(14), style.TextColor(style.Palette.Text.Alpha(0.88)), style.LineHeight(1.72))
			}
			if strings.TrimSpace(it.Comment) != "" {
				ui.Row().Style(style.Padding(6, 0, 6, 12), style.BorderColor(style.Palette.Accent.Alpha(0.55)), style.BorderWidth(0, 0, 0, 2)).Children(func() {
					ui.Text(tr("Why it matters: ")+it.Comment).
						Style(style.FontSize(13), style.TextColor(textSoft()), style.LineHeight(1.62), style.Grow(1), style.MinWidth(0))
				})
			}
			ui.Row().Style(style.Gap(10), style.Padding(2, 0, 0, 0), style.Align(style.Center)).Children(func() {
				if matchedItem != nil {
					quietButton(tr("Read in app")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
						a.openReader(*matchedItem)
					}))
					laterLabel := tr("Later")
					if matchedItem.ReadStatus == 2 {
						laterLabel = tr("Remove later")
					}
					quietButton(laterLabel).Style(style.FontSize(11.5)).OnClick(a.action(func() {
						a.toggleReadLater(*matchedItem)
					}))
				}
				if strings.TrimSpace(it.Link) != "" {
					quietButton(tr("Open original")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
						_ = openExternal(it.Link)
					}))
				}
			})
		}
	})
}

func (a *App) findLocalItemByURL(rawURL string) *Item {
	target := strings.TrimSpace(rawURL)
	if target == "" {
		return nil
	}
	for i := range a.todayPicks {
		if a.todayPicks[i].URL == target {
			return &a.todayPicks[i]
		}
	}
	for i := range a.items {
		if a.items[i].URL == target {
			return &a.items[i]
		}
	}
	return nil
}

// formatCount groups thousands, so a day with many items stays readable.
func formatCount(n int) string {
	s := fmt.Sprint(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	head := len(s) % 3
	if head > 0 {
		b.WriteString(s[:head])
	}
	for i := head; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteString(",")
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// latestReportFor returns the newest report whose date is today.
func (a *App) latestReportForToday() *ReportListItem {
	today := time.Now().Format("2006-01-02")
	for i := range a.dailyList {
		if a.dailyList[i].ReportDate == today {
			return &a.dailyList[i]
		}
	}
	return nil
}

func reportTypeLabel(t string) string {
	switch t {
	case "morning":
		return tr("Morning digest")
	case "evening":
		return tr("Evening digest")
	case "daily":
		return tr("Daily digest")
	}
	if t == "" {
		return tr("Daily digest")
	}
	return t
}

func (a *App) openDaily(date, typ string) {
	a.dailyPicked = true
	a.chooseDaily(date, typ)
	a.navigate("daily")
}

func joinNonEmpty(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}
