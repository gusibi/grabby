package nativeui

import (
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cardSurface is the standard white card: a hairline border and, in the light
// theme, a soft shadow that lifts it off the page the way AppKit panels sit.
func cardSurface(radius float32) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	e := ui.Column().Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(radius))
	if !t.Dark {
		e = e.Style(style.Shadow(style.BoxShadow{X: 0, Y: 7, Blur: 22, Spread: -8, Color: style.Hex("#000000").Alpha(0.10)}))
	}
	return e
}

// quietButton is the secondary action: no face until the pointer arrives, so
// an inspector full of actions reads as text instead of a wall of gray boxes.
func quietButton(label string) ui.Element {
	return quietButtonDisabled(label, false)
}

// quietButtonDisabled is quietButton with an explicit disabled state, for an
// action that only makes sense while another one is running.
func quietButtonDisabled(label string, disabled bool) ui.Element {
	b := ui.ButtonBase().Style(style.Padding(5, 10), style.Radius(8), style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.
		Text), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true})).Disabled(disabled)

	if disabled {
		b.Style(style.TextColor(style.Palette.TextMuted))
		b.Children(func() { ui.Text(label) })
		return b
	}
	b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))
	b.Children(func() { ui.Text(label) })
	return b
}

// primaryButton is the one accent action on a page. It takes its disabled
// state up front: a disabled button has to lose the accent fill as it is
// built, not after.
func primaryButton(label string, disabled bool) ui.Element {
	b := ui.ButtonBase().Style(style.Padding(5, 12), style.Radius(8), style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.
		AccentText), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true})).Disabled(disabled)

	if disabled {
		b.Style(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.TextMuted))
	} else {
		b.Style(style.Background(style.Palette.Accent),
			style.Hover(style.Background(style.Palette.AccentHover)),
			style.Pressed(style.Background(style.Palette.AccentPressed)))
	}
	b.Children(func() { ui.Text(label) })
	return b
}

// numberStepper pairs the arrow control with the value it edits: the stock
// stepper draws only arrows, as AppKit's does beside a field, so the number
// gets its own readout or the setting is invisible while you change it.
func numberStepper(value *float64, lo, hi, step float64, suffix string, changed func()) {
	signal, save := draftSignal(value)
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(56), style.Height(24), style.Radius(7), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%g%s", signal.Get(), suffix) }).Style(style.FontSize(12.5), style.FontWeight(600))
		})
		ui.Stepper(signal, lo, hi, step).OnChange(func() {
			save()
			changed()
		})
	})
}

// pill draws the round filter tag used above the feeds.
func pill(label string, selected bool) ui.Element {
	b := ui.ButtonBase().Style(style.Padding(4, 11), style.Radius(99), style.FontSize(11.5), style.FontWeight(500))
	b.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true}))
	switch {
	case selected:
		b.Style(style.Background(style.Palette.Accent.Alpha(0.12))).Style(style.TextColor(style.Palette.Accent))
	default:
		b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.TextColor(style.Palette.TextMuted))
	}
	b.Children(func() { ui.Text(label) })
	return b
}

// flatPanel is a card without padding for lists that draw their own rows.
func flatPanel(fn func()) ui.Element {
	return cardSurface(16).Style(style.Overflow(style.Clip)).Children(fn)
}

func hint(s string) {
	ui.Text(s).Style(style.FontSize(12), style.TextColor(textSoft()), style.LineHeight(1.55))
}

// chip is a small rounded label, as the web UI's category pills.
func chip(label string, fg, bg style.Color) ui.Element {
	return ui.Box().Style(style.Padding(3, 9), style.Radius(99), style.Background(bg), style.NoShrink(true)).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.TextColor(fg), style.FontWeight(550), style.MaxLines(1))
	})
}

func softChip(label string) ui.Element {
	return chip(label, style.Palette.TextMuted, bgSubtle())
}

func accentChip(label string) ui.Element {
	return chip(label, style.Palette.Accent, style.Palette.Accent.Alpha(0.12))
}

func dangerChip(label string) ui.Element {
	return chip(label, style.Palette.Danger, style.Palette.Danger.Alpha(0.12))
}

// iconButton is a compact toolbar button with an icon and an accessible label.
func iconButton(svg *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Style(style.Padding(6, 8), style.Radius(8), style.TextColor(style.Palette.TextMuted), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true}))
	b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))
	b.Children(func() { ui.Icon(svg).Style(style.Width(15), style.Height(15)) })
	return b.Label(label).Tooltip(label)
}

func iconTextButton(svg *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Style(style.Padding(5, 10), style.Radius(8), style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true}))
	b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))
	b.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(svg).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			ui.Text(label)
		})
	})
	return b.Label(label)
}

// statItem is one figure of statsBar: a value and its label.
type statItem struct {
	Value string
	Label string
	Size  float32
}

// statsBar gathers figures into one grouped card, separated by hairlines,
// instead of a row of individually boxed tiles.
func statsBar(items ...statItem) ui.Element {
	return cardSurface(16).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			for i, it := range items {
				if i > 0 {
					verticalDivider().Style(style.Height(32))
				}
				size := it.Size
				if size == 0 {
					size = 26
				}
				ui.Column().Style(style.Gap(4), style.Padding(15, 20), style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Text(it.Value).Style(style.FontSize(size), style.FontWeight(700), style.MaxLines(1), style.LetterSpacing(-0.4))
					ui.Text(it.Label).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(textSoft()), style.LetterSpacing(0.1), style.MaxLines(1))
				})
			}
		})
	})
}

// usageChart draws a week of requests as horizontal bars. Rows read the same
// way with one busy day as with seven, where vertical bars leave a lone
// block floating over an empty plot.
func usageChart(days []UsageByDay) ui.Element {
	maxReq := int64(1)
	for _, d := range days {
		if d.Requests > maxReq {
			maxReq = d.Requests
		}
	}
	return ui.Column().Style(style.Gap(7), style.MaxWidth(560)).Children(func() {
		for _, d := range days {
			d := d
			frac := float32(d.Requests) / float32(maxReq)
			count := fmt.Sprint(d.Requests)
			if d.Requests == 0 {
				count = "—"
			}
			row := ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(shortDay(d.Day)).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.Width(34), style.NoShrink(true))
				ui.Row().Style(style.Grow(1), style.Height(6), style.Radius(3), style.Background(bgSubtle())).Children(func() {
					if frac > 0 {
						ui.Box().Style(style.Grow(frac), style.Height(6), style.Radius(3), style.Background(style.Palette.Accent.Alpha(0.5)))
					}
					if frac < 1 {
						ui.Box().Style(style.Grow(1-frac), style.Height(6))
					}
				})
				ui.Text(count).Style(style.FontSize(10.5), style.TextColor(textSoft()), style.Width(40), style.TextAlign(style.End), style.NoShrink(true))
			})
			row.Tooltip(fmt.Sprintf(tr("%s · %d requests · %s tokens"), d.Day, d.Requests, humanTokens(d.Tokens)))
		}
	})
}

func shortDay(day string) string {
	if len(day) >= 10 {
		if t, err := time.Parse("2006-01-02", day); err == nil {
			if uiLanguage() == LanguageZH {
				return t.Format("01-02")
			}
			return t.Format("Jan 2")
		}
		return day[5:10]
	}
	return day
}

func emptyState(title, description string) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(48)).Children(func() {
		ui.Box().Style(style.Width(52), style.Height(52), style.Radius(26), style.Background(bgSubtle()), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconInbox).Style(style.Width(24), style.Height(24), style.TextColor(textSoft()))
		})
		ui.Text(title).Style(style.FontSize(15), style.FontWeight(600))
		if description != "" {
			ui.Text(description).Style(style.FontSize(12.5), style.TextColor(textSoft()), style.TextAlign(style.Center), style.MaxWidth(380), style.LineHeight(1.5))
		}
	})
}

func keyValue(key, value string) {
	ui.Row().Style(style.Gap(12)).Children(func() {
		ui.Text(key).Style(style.FontSize(12), style.TextColor(textSoft()), style.Width(96), style.NoShrink(true))
		ui.Text(value).Style(style.FontSize(12.5), style.Grow(1))
	})
}

// itemMonogram draws the deterministic gradient cover used by cards and rows.
func itemMonogram(label string, size float32) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	from := style.Hex("#fa2d48").Alpha(0.16)
	to := style.Hex("#fa2d48").Alpha(0.06)
	initial := "G"
	if s := strings.TrimSpace(label); s != "" {
		initial = strings.ToUpper(string([]rune(s)[0]))
	}
	if t.Dark {
		from = style.Hex("#ff453a").Alpha(0.22)
		to = style.Hex("#ff453a").Alpha(0.08)
	}
	return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size*0.24), ui.GradientFill(ui.LinearGradient{From: from, To: to, Angle: 135}), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Text(initial).Style(style.FontSize(size*0.4), style.FontWeight(700), style.TextColor(style.Palette.Accent))
	})
}

func hueFor(s string) float32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return float32(h.Sum32()%360) - 180
}

func scoreMark(score int) ui.Element {
	return scoreChip(float64(score))
}

// scoreChip shows a quality score, tinted by how high it is.
func scoreChip(score float64) ui.Element {
	fg, bg := style.Palette.TextMuted, bgSubtle()
	if score >= 8 {
		fg, bg = style.Palette.Success, style.Palette.Success.Alpha(0.13)
	} else if score >= 6 {
		fg, bg = style.Palette.Warning, style.Palette.Warning.Alpha(0.13)
	}
	return chip(fmt.Sprintf("%.1f", score), fg, bg)
}

func starIcon(starred bool) *ui.SVG {
	if starred {
		return iconStar
	}
	return iconStarLine
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if uiLanguage() == LanguageZH {
		return t.Local().Format("01-02")
	}
	return t.Local().Format("Jan 2")
}

func timeAgo(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return tr("just now")
	case d < time.Hour:
		return fmt.Sprintf(tr("%dm ago"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(tr("%dh ago"), int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf(tr("%dd ago"), int(d.Hours()/24))
	default:
		return t.Local().Format("2006-01-02")
	}
}

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

func cleanSummary(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// shortSourceLabel trims a feed's display name at its subtitle separator, so
// "钛媒体: 引领未来商业与生活新知" reads as "钛媒体" on a card.
func shortSourceLabel(it Item) string {
	s := strings.TrimSpace(sourceLabel(it))
	for _, sep := range []string{"：", ":", " — ", " - ", " | ", "｜"} {
		if i := strings.Index(s, sep); i >= 2 {
			return strings.TrimSpace(s[:i])
		}
	}
	return truncate(s, 18)
}

func sourceLabel(it Item) string {
	if it.OriginSource != "" {
		return it.OriginSource
	}
	if it.SourceCategory != "" {
		return it.SourceCategory
	}
	return "Grabby"
}
