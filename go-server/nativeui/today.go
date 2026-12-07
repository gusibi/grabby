package nativeui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// today is the focused daily front page:
//   - Tab 0 ("Today's picks", default): shows today's curated AI digest
//     expanded directly on screen, or falls back to today's VIP/high-score
//     picks (and then today's items) when the digest hasn't been generated yet.
//   - Tab 1 ("All today"): the complete today stream with search, filters,
//     story grouping, save-as-channel, and mark-all-read.
func (a *App) today(c *ui.Context) ui.Element {
	return ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(24, 30).Gap(18).Children(func() {
			a.errorBanner(c)
			a.unhealthySourcesBanner(c)

			items := a.currentItems()
			totalToday := a.stats.TodayCount
			if totalToday == 0 && len(items) > 0 {
				totalToday = len(items)
			}

			// Single clean header strip: segmented mode toggle on the left,
			// one contextual action on the right.
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				allLabel := tr("All today")
				if totalToday > 0 {
					allLabel = fmt.Sprintf(tr("All today (%s)"), formatCount(totalToday))
				}
				ui.Segmented(c, &a.todayTab, tr("Today's picks"), allLabel)
				ui.Spacer(c).Grow(1)

				if a.todayTab == 0 {
					if a.dailyBusy {
						ui.Spinner(c)
					}
					if a.todayDaily != nil && a.todayDaily.ReportDate == time.Now().Format("2006-01-02") {
						r := a.todayDaily
						if quietButton(c, tr("Regenerate")).FontSize(12).Clicked() {
							a.generateReport(r.ReportDate, r.ReportType)
						}
					} else {
						todayDate := time.Now().Format("2006-01-02")
						if primaryButton(c, tr("Generate picks"), a.dailyBusy).Clicked() {
							a.generateReport(todayDate, "daily")
						}
					}
				} else {
					if quietButton(c, map[bool]string{true: tr("Grouped"), false: tr("Group stories")}[a.clusterStories]).FontSize(12).Clicked() {
						a.clusterStories = !a.clusterStories
					}
					if quietButton(c, tr("Save channel")).FontSize(12).Clicked() {
						a.openSaveFeedDialog("today")
					}
					if quietButton(c, tr("Mark all read")).FontSize(12).Clicked() {
						a.markAllRead("today")
					}
				}
			})

			if a.todayTab == 0 {
				a.todayPicksView(c, items)
				return
			}
			a.todayAllView(c, items)
		})
	})
}

func (a *App) todayPicksView(c *ui.Context, allTodayItems []Item) {
	if a.todayDaily != nil && a.todayDaily.ReportDate == time.Now().Format("2006-01-02") {
		a.todayInlineDigest(c, a.todayDaily)
		return
	}

	// Digest not yet generated: show a quiet one-line notice and immediately
	// surface today's high-score / VIP picks (falling back to today's items).
	ui.Row(c).Padding(10, 14).Gap(10).AlignItems(ui.Center).Radius(10).
		Background(bgSubtle(c)).Children(func() {
		ui.Text(c, tr("Today's AI digest is not generated yet. Showing today's recommended picks below.")).
			FontSize(12.5).TextColor(textSoft(c)).Grow(1)
		if quietButton(c, tr("All today")).FontSize(11.5).Clicked() {
			a.todayTab = 1
		}
	})

	picks := a.todayPicks
	if len(picks) == 0 {
		picks = allTodayItems
	}
	if len(picks) == 0 {
		emptyState(c, tr("Nothing for today yet"), tr("New items from your subscribed sources will appear here automatically."))
		return
	}
	a.feedPanel(c, picks)
}

func (a *App) todayAllView(c *ui.Context, items []Item) {
	a.searchBar(c, "today")
	a.filter(c, "today")
	a.contentTypeRow(c, "today")

	if len(items) == 0 {
		emptyState(c, tr("Nothing for today yet"), tr("Try another type or source, or clear the filters. Everything from today is also in the library."))
		return
	}
	a.feedPanel(c, items)
	a.loadMoreRow(c, "today")
}

// todayInlineDigest renders today's generated digest as a clean, left-aligned
// editorial article constrained to a comfortable reading measure.
func (a *App) todayInlineDigest(c *ui.Context, d *DailyReport) {
	title := d.Title
	if title == "" {
		title = tr("Grabby Digest")
	}

	t := c.Theme()
	ui.Column(c).MaxWidth(780).Gap(22).Padding(4, 0, 28, 0).Children(func() {
		// Article masthead: bold left-aligned title + subtle metadata line.
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(26).FontWeight(700).LetterSpacing(-0.5).LineHeight(1.28)
			meta := joinNonEmpty(
				reportTypeLabel(d.ReportType),
				d.ReportDate,
				fmt.Sprintf(trn(d.TotalItems, "%d scanned", "%d scanned"), d.TotalItems),
				fmt.Sprintf(trn(d.QualityItems, "%d highlights", "%d highlights"), d.QualityItems),
			)
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, meta).FontSize(12.5).TextColor(textSoft(c)).Grow(1)
				if quietButton(c, tr("Digest archive")).FontSize(11.5).Clicked() {
					a.openDaily(d.ReportDate, d.ReportType)
				}
			})
		})

		ui.Divider(c)

		if d.Format != "json" {
			markdown.View(c, d.Content, nil)
			return
		}

		var doc dailyDoc
		if err := json.Unmarshal([]byte(d.Content), &doc); err != nil || len(doc.Sections) == 0 {
			markdown.View(c, d.Content, nil)
			return
		}

		// Editorial overview / lead paragraph when present.
		if ov := strings.TrimSpace(doc.Overview); ov != "" {
			ui.Row(c).Padding(12, 16).Radius(8).Background(bgSubtle(c)).
				BorderWidth(0, 0, 0, 3).BorderColor(t.Accent).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, tr("Today's overview")).FontSize(12).FontWeight(650).TextColor(t.Accent)
					ui.Text(c, ov).FontSize(14).TextColor(t.Text).LineHeight(1.7)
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

			ui.Column(c).Gap(4).Padding(6, 0, 0, 0).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 0, 8, 0).Children(func() {
					ui.Text(c, orDefault(sec.Title, key)).FontSize(17.5).FontWeight(700).LetterSpacing(-0.3).Grow(1)
					ui.Text(c, fmt.Sprintf("%d", len(sec.Items))).FontSize(12).TextColor(textFaint(c))
				})
				ui.Divider(c)

				for idx, it := range sec.Items {
					itemKey := fmt.Sprintf("%s:%d", key, idx)
					if idx > 0 {
						ui.Divider(c)
					}
					a.todayDigestRow(c, itemKey, idx+1, it, isHeadline)
				}
			})
		}
	})
}

func (a *App) todayDigestRow(c *ui.Context, key string, num int, it dailyDocItem, isHeadline bool) {
	if a.todayExpanded == nil {
		a.todayExpanded = map[string]bool{}
	}
	// Default to expanded for all items so the page reads smoothly like an article;
	// clicking the title still collapses/expands when scanning quickly.
	expanded, hasToggle := a.todayExpanded[key]
	if !hasToggle {
		expanded = true
	}

	t := c.Theme()
	matchedItem := a.findLocalItemByURL(it.Link)

	ui.Column(c).Padding(14, 0).Gap(8).Children(func() {
		// Strictly left-aligned article subheading (Grow(1) prevents ButtonBase centering).
		titleBtn := ui.ButtonBase(c).Padding(0).Cursor(ui.CursorPointer).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Start).Children(func() {
				titleSize := float32(15.5)
				if isHeadline {
					titleSize = 17
				}
				ui.Text(c, fmt.Sprintf("%d. %s", num, it.Title)).
					FontSize(titleSize).FontWeight(650).LineHeight(1.42).LetterSpacing(-0.2).
					Grow(1).MinWidth(0)
				if it.Score != "" {
					ui.Text(c, it.Score).FontSize(12).FontWeight(600).TextColor(t.Accent).Shrink(0)
				}
			})
		})
		if titleBtn.Clicked() {
			a.todayExpanded[key] = !expanded
		}

		if it.Source != "" {
			ui.Text(c, it.Source).FontSize(12).TextColor(textFaint(c))
		}

		if expanded {
			if strings.TrimSpace(it.Summary) != "" {
				ui.Text(c, it.Summary).FontSize(14).TextColor(t.Text.Alpha(0.88)).LineHeight(1.72)
			}
			if strings.TrimSpace(it.Comment) != "" {
				ui.Row(c).Padding(6, 0, 6, 12).BorderWidth(0, 0, 0, 2).BorderColor(t.Accent.Alpha(0.55)).Children(func() {
					ui.Text(c, tr("Why it matters: ")+it.Comment).
						FontSize(13).TextColor(textSoft(c)).LineHeight(1.62).Grow(1).MinWidth(0)
				})
			}
			ui.Row(c).Gap(10).Padding(2, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				if matchedItem != nil {
					if quietButton(c, tr("Read in app")).FontSize(11.5).Clicked() {
						a.openReader(*matchedItem)
					}
					laterLabel := tr("Later")
					if matchedItem.ReadStatus == 2 {
						laterLabel = tr("Remove later")
					}
					if quietButton(c, laterLabel).FontSize(11.5).Clicked() {
						a.toggleReadLater(*matchedItem)
					}
				}
				if strings.TrimSpace(it.Link) != "" {
					if quietButton(c, tr("Open original")).FontSize(11.5).Clicked() {
						_ = openExternal(it.Link)
					}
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
