package nativeui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	captureFilterAll     = ""
	captureFilterSuccess = "success"
	captureFilterFailed  = "failed"
)

func captureActionLabel(action string) string {
	switch action {
	case "extract":
		return tr("Page extract")
	case "screenshot":
		return tr("Page screenshot")
	case "page_script":
		return tr("Page script")
	case "fetch_api":
		return tr("In-page request")
	case "intercept":
		return tr("Network intercept")
	case "ui_action":
		return tr("Page action")
	case "twitter_search":
		return tr("X search")
	case "twitter_timeline":
		return tr("X timeline")
	case "twitter_likes":
		return tr("X likes")
	case "reddit_thread":
		return tr("Reddit thread")
	case "reddit_subreddit":
		return tr("Reddit subreddit")
	case "reddit_search":
		return tr("Reddit search")
	case "xhs_note":
		return tr("Xiaohongshu note")
	case "xhs_search":
		return tr("Xiaohongshu search")
	case "xhs_user_notes":
		return tr("Xiaohongshu user notes")
	}
	return action
}

// captureLogicalCount appends the amount grabbed when the server summary does
// not already contain a number (older rows or custom actions).
func captureLogicalCount(log CaptureLog) string {
	if log.Count <= 0 {
		return ""
	}
	switch log.Action {
	case "extract", "fetch_api":
		return fmt.Sprintf("%d 字符", log.Count)
	default:
		return fmt.Sprintf("%d 条", log.Count)
	}
}

func captureStatusLabel(status string) string {
	switch status {
	case "", "success":
		return tr("Success")
	}
	return logStatusLabel(status)
}

// captureFiltered splits the current log list into what the active filter
// shows plus the success/failure totals used by the filter controls.
func (a *App) captureFiltered() (visible []CaptureLog, success, failed int) {
	for _, l := range a.captureLogs {
		if l.Status == "success" {
			success++
		} else {
			failed++
		}
		switch a.captureLogFilter {
		case captureFilterSuccess:
			if l.Status != "success" {
				continue
			}
		case captureFilterFailed:
			if l.Status == "success" {
				continue
			}
		}
		visible = append(visible, l)
	}
	return visible, success, failed
}

func captureDayLabel(t time.Time) string {
	now := time.Now()
	startOfDay := func(v time.Time) time.Time {
		y, m, d := v.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, v.Location())
	}
	days := int(startOfDay(now).Sub(startOfDay(t)).Hours() / 24)
	switch days {
	case 0:
		return tr("Today")
	case 1:
		return tr("Yesterday")
	}
	return dateLong(t)
}

func (a *App) captureLogFilterButton(label, value string, count int) ui.Element {
	selected := a.captureLogFilter == value
	b := ui.ButtonBase().Style(
		style.Padding(5, 11),
		style.Radius(8),
		style.FontSize(13),
		style.FontWeight(550),
		ui.Animate(&ui.Transition{
			Animation: ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut},
			Colors:    true,
		}),
	)
	if selected {
		b.Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))
	} else {
		b.Style(
			style.TextColor(style.Palette.TextMuted),
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Pressed(style.Background(style.Palette.SurfacePressed)),
		)
	}
	b.Label(label)
	b.Children(func() { ui.Text(fmt.Sprintf("%s %d", label, count)) })
	return b.OnClick(a.action(func() { a.captureLogFilter = value }))
}

func captureEmptyState(title, description string) {
	ui.Column().Style(
		style.Width(style.Fill),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Gap(5),
		style.Padding(40, 16),
	).Children(func() {
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(650), style.MaxLines(1))
		ui.Text(description).Style(style.FontSize(13), style.TextColor(textSoft()), style.MaxLines(2))
	})
}

func (a *App) captureLogRow(t *ui.Theme, l CaptureLog) {
	statusColor := logStatusColor(l.Status, t)
	ui.Row().Style(
		style.Padding(9, 4),
		style.Gap(11),
		style.MinWidth(0),
		style.Align(style.Start),
	).Children(func() {
		ui.Box().Style(
			style.Width(7),
			style.Height(7),
			style.Radius(99),
			style.Background(statusColor),
			style.MarginTop(6),
			style.NoShrink(true),
		)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Row().Style(
				style.Gap(8),
				style.Wrap(true),
				style.Align(style.Center),
				style.MinWidth(0),
			).Children(func() {
				ui.Text(captureActionLabel(l.Action)).Style(style.FontSize(13), style.FontWeight(650))
				ui.Text(captureStatusLabel(l.Status)).Style(style.FontSize(13), style.FontWeight(550), style.TextColor(statusColor))
				ui.Text(l.CreatedAt.Local().Format("01-02 15:04:05")).Style(style.FontSize(13), style.TextColor(textSoft()))
				if l.DurationMS > 0 {
					ui.Text(fmt.Sprintf("%dms", l.DurationMS)).Style(style.FontSize(13), style.TextColor(textFaint()))
				}
			})
			target := firstNonEmptyStr(l.Title, l.Target, tr("(no target)"))
			ui.Text(target).Tooltip(target).Style(
				style.FontSize(14),
				style.FontWeight(600),
				style.MinWidth(0),
				style.MaxLines(2),
			)
			if l.Target != "" && l.Target != l.Title && l.Target != target {
				ui.Text(l.Target).Tooltip(l.Target).Style(
					style.FontSize(13),
					style.TextColor(textSoft()),
					style.Font("monospace"),
					style.MinWidth(0),
					style.MaxLines(1),
				)
			}
			if l.ErrorMessage != "" {
				ui.Text(l.ErrorMessage).Tooltip(l.ErrorMessage).Style(
					style.FontSize(13),
					style.TextColor(t.Danger),
					style.MinWidth(0),
					style.MaxLines(2),
				)
			}
			detail := l.Summary
			if l.Status == "success" {
				if count := captureLogicalCount(l); count != "" && !strings.Contains(detail, count) {
					if detail == "" {
						detail = count
					} else {
						detail += " · " + count
					}
				}
			}
			if detail != "" && detail != l.ErrorMessage {
				ui.Text(detail).Tooltip(detail).Style(
					style.FontSize(13),
					style.TextColor(textSoft()),
					style.MinWidth(0),
					style.MaxLines(2),
				)
			}
		})
	})
}

func (a *App) captureLogsDialog() {
	if !a.captureLogsOpen {
		return
	}
	c := ui.Current()
	t := c.Theme()
	visible, success, failed := a.captureFiltered()
	ui.Dialog(a.dialogOpen(&a.captureLogsOpen), func(panel ui.Element) {
		title := tr("Capture log")
		panel.Label(title).Style(
			style.Width(func() float32 { return c.Size().Get().Width - 32 }),
			style.Height(func() float32 { return c.Size().Get().Height - 48 }),
			style.MinWidth(0), style.MaxWidth(780), style.MaxHeight(620),
			style.Align(style.Stretch), style.Gap(12), style.Overflow(style.Clip),
		)

		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Text(title).Style(
				style.FontSize(18),
				style.FontWeight(700),
				style.MaxLines(1),
				style.Grow(1),
				style.MinWidth(0),
			)
			ui.Text(trn(len(a.captureLogs), "%d capture", "%d captures")).Style(
				style.FontSize(13),
				style.TextColor(textSoft()),
				style.NoShrink(true),
			)
		})
		ui.Text(tr("Every on-demand capture records what was fetched, when, and how much. Subscription runs keep their own fetch logs.")).Style(
			style.FontSize(13),
			style.TextColor(textSoft()),
			style.LineHeight(1.5),
		)

		ui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			a.captureLogFilterButton(tr("All"), captureFilterAll, len(a.captureLogs))
			a.captureLogFilterButton(tr("Success"), captureFilterSuccess, success)
			a.captureLogFilterButton(tr("Failed"), captureFilterFailed, failed)
		})
		ui.Divider()

		ui.ScrollView().TrackScroll(a.scrollState("capture:logs")).
			Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(2)).Children(func() {
				if len(a.captureLogs) == 0 {
					captureEmptyState(
						tr("No capture logs yet"),
						tr("Run a capture from the browser extension and it will show up here."),
					)
					return
				}
				if len(visible) == 0 {
					captureEmptyState(tr("No matching captures"), tr("Try another filter."))
					return
				}

				type dayGroup struct {
					key  string
					date time.Time
					logs []CaptureLog
				}
				var groups []dayGroup
				for _, l := range visible {
					created := l.CreatedAt.Local()
					key := created.Format("2006-01-02")
					if len(groups) == 0 || groups[len(groups)-1].key != key {
						groups = append(groups, dayGroup{key: key, date: created})
					}
					last := len(groups) - 1
					groups[last].logs = append(groups[last].logs, l)
				}

				for _, g := range groups {
					ui.Row().Style(
						style.Padding(12, 4, 4, 4),
						style.Gap(8),
						style.Align(style.Center),
					).Children(func() {
						ui.Text(captureDayLabel(g.date)).Style(
							style.FontSize(13),
							style.FontWeight(650),
							style.TextColor(textSoft()),
						)
						ui.Text(fmt.Sprintf("%d", len(g.logs))).Style(
							style.FontSize(13),
							style.TextColor(textFaint()),
						)
					})
					for i, l := range g.logs {
						a.captureLogRow(t, l)
						if i < len(g.logs)-1 {
							ui.Divider()
						}
					}
				}
			})
		})

		ui.Divider()
		ui.Row().Style(style.Justify(style.End), style.NoShrink(true)).Children(func() {
			quietButton(tr("Close")).OnClick(a.action(func() { a.captureLogsOpen = false }))
		})
	})
}
