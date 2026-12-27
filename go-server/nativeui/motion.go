package nativeui

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// One motion language for the whole desktop app. Values are chosen so a
// change reads as cause and effect: press and hover answer at once, controls
// settle in a short beat, overlays and pages arrive from their place and leave
// faster than they came. Hover, press and content changes never animate a
// size, so controls and long feeds stay at full frame rate.
const (
	motionPress      = 70 * time.Millisecond
	motionInstant    = 100 * time.Millisecond
	motionMicro      = 110 * time.Millisecond
	motionControl    = 160 * time.Millisecond
	motionPage       = 130 * time.Millisecond
	motionOverlay    = 180 * time.Millisecond
	motionOverlayOut = 110 * time.Millisecond
)

var (
	// easeStandard starts quickly and settles softly, the feel of a view
	// coming to rest.
	easeStandard = ui.CubicBezier(0.22, 1, 0.36, 1)
	// easeMicro is the short response of a control under the hand.
	easeMicro = ui.CubicBezier(0.2, 0, 0, 1)
	// easeLeave is for things on their way out: quick, no lingering.
	easeLeave = ui.CubicBezier(0.4, 0, 1, 1)
	// easePress answers on pointer-down, before any curve can lag.
	easePress = ui.EaseOut
)

// microTransition is for hover, press, color, shadow and radius changes on
// something the user touches often. It never changes layout.
func microTransition() *ui.Transition {
	return &ui.Transition{
		Animation: ui.Animation{Duration: motionMicro, Ease: easeMicro},
		Colors:    true, Opacity: true, Shadow: true, Pose: true, Radius: true,
	}
}

// controlTransition is the same language for a selection or state that
// carries a little more weight than a hover: a segment, a tab, a nav row.
func controlTransition() *ui.Transition {
	return &ui.Transition{
		Animation: ui.Animation{Duration: motionControl, Ease: easeMicro},
		Colors:    true, Opacity: true, Shadow: true, Pose: true, Radius: true,
	}
}

// navTransition is controlTransition without shadows: the sidebar is flat,
// and its selected row should only change color and icon weight.
func navTransition() *ui.Transition {
	return &ui.Transition{
		Animation: ui.Animation{Duration: motionControl, Ease: easeMicro},
		Colors:    true, Opacity: true, Pose: true,
	}
}

// pageTransition is for a page, tab body or content region arriving and
// leaving. Position is left off: pages reflow instead of gliding.
func pageTransition() *ui.Transition {
	return &ui.Transition{
		Animation:    ui.Animation{Duration: motionPage, Ease: easeMicro},
		ExitDuration: motionInstant,
		ExitEase:     easeLeave,
		Opacity:      true,
		Pose:         true,
	}
}

// overlayTransition is shared by dialogs, popovers and toasts.
func overlayTransition() *ui.Transition {
	return &ui.Transition{
		Animation:    ui.Animation{Duration: motionOverlay, Ease: easeMicro},
		ExitDuration: motionOverlayOut,
		ExitEase:     easeLeave,
		Colors:       true,
		Opacity:      true,
		Shadow:       true,
		Pose:         true,
		Radius:       true,
	}
}

// rowTransition keeps list rows in place while they move and lets them fade
// on the way in or out. Size is never animated; rows change layout at once.
func rowTransition() *ui.Transition {
	return &ui.Transition{
		Animation:    ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0}},
		ExitDuration: motionMicro,
		ExitEase:     easeLeave,
		Colors:       true,
		Opacity:      true,
		Shadow:       true,
		Pose:         true,
		Position:     true,
	}
}

// pageEnter is a quiet cross-fade. Top-level pages are peers, not places to
// the left or right, so they neither slide nor rise: a fade says the content
// changed without making the eye chase moving blocks. Reduced motion keeps
// this fade, which is not spatial.
var pageEnter = style.Of(
	style.Enter(style.Opacity(0)),
	style.Exit(style.Opacity(0)),
)

// contentEnter is a small rise for content inside a page, such as a reader
// article or an onboarding step.
var contentEnter = style.Of(
	style.Enter(style.Opacity(0), style.Translate(0, 4)),
	style.Exit(style.Opacity(0)),
)

// listEnter is a shorter rise for rows and cards.
var listEnter = style.Of(
	style.Enter(style.Opacity(0), style.Translate(0, 5)),
	style.Exit(style.Opacity(0)),
)

// overlayEnter gives panels a slight scale and lift from their edge; gooey
// travel is avoided so the change stays quick and calm.
var overlayEnter = style.Of(
	style.Enter(style.Opacity(0), style.Translate(0, 4), style.Scale(0.98)),
	style.Exit(style.Opacity(0), style.Translate(0, 2), style.Scale(0.985)),
)

// dialogChrome applies the shared overlay motion and surface to a DialogBase
// panel, in place of the stock Dialog look that cannot animate.
func dialogChrome(panel ui.Element, extra ...style.Attr) {
	attrs := []style.Attr{
		style.MinWidth(280), style.MaxWidth(560), style.Padding(20), style.Gap(12), style.Radius(14),
		style.Background(style.Palette.Surface),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.Shadow(style.BoxShadow{Y: 18, Blur: 48, Spread: -12, Color: style.RGBA(0, 0, 0, 0.32)}),
		style.Of(ui.Animate(overlayTransition()), overlayEnter),
	}
	attrs = append(attrs, extra...)
	panel.Style(attrs...)
}

// popoverChrome styles a PopoverBase panel: the stock popover look plus the
// same entrance as dialogs, flipped to come from the anchor's side.
func popoverChrome(panel ui.Element) {
	tr := overlayTransition()
	tr.Flip = true
	panel.Style(
		style.Padding(4), style.Gap(4), style.MinWidth(120), style.Radius(10),
		style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Spread: -4, Color: style.RGBA(0, 0, 0, 0.22)}),
		ui.Animate(tr),
		style.Enter(style.Opacity(0), style.Translate(0, -4), style.Scale(0.98)),
		style.Exit(style.Opacity(0), style.Translate(0, -2), style.Scale(0.985)),
	)
}

func dialogBackdrop(backdrop ui.Element) {
	backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.42)))
}

// scrollSmooth is a restrained ease for programmatic scrolling, such as the
// AI transcript following new text.
var scrollSmooth = ui.Animation{Duration: 220 * time.Millisecond, Ease: easeStandard}

// toastViewport installs the app's own toast look: the stock theme's toast
// appears and leaves abruptly. Cards stack above the bottom edge with the
// same overlay motion as dialogs. Errors keep the same path and add a signal
// dot instead of shaking or flashing.
func toastViewport() {
	ui.ToastViewportBase(func(v ui.Element) {
		// The viewport spans the bottom edge even when no toast is showing;
		// let clicks reach the sidebar and page underneath it. Toasts
		// themselves remain interactive.
		v.PassThrough(true).Style(
			style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0),
			style.Padding(16, 16, 18, 16), style.Align(style.Center), style.Gap(8),
		)
	}, func(t ui.ToastParts) {
		dot := style.Palette.Success
		if t.Type == "error" {
			dot = style.Palette.Danger
		}
		t.Root.Style(
			style.MinWidth(220), style.MaxWidth(480),
			style.Padding(10, 14), style.Radius(12), style.Background(style.Palette.Inverse),
			style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, 0.08)),
			style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Spread: -8, Color: style.RGBA(0, 0, 0, 0.35)}),
			style.Of(ui.Animate(overlayTransition()),
				style.Enter(style.Opacity(0), style.Translate(0, 8), style.Scale(0.98)),
				style.Exit(style.Opacity(0), style.Translate(0, 4), style.Scale(0.985))),
		)
		t.Root.Children(func() {
			ui.Row().Style(style.Gap(9), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(t.Title).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(style.Palette.InverseText))
					if t.Description != "" {
						ui.Text(t.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.InverseText), style.Opacity(0.72), style.MaxLines(2))
					}
				})
				if t.Action != "" {
					b := t.ActionButton().Label(t.Action)
					b.Style(
						style.Padding(3, 8), style.Radius(6), style.TextColor(style.Palette.InverseText), style.FontSize(12), style.FontWeight(600),
						style.Background(style.RGBA(255, 255, 255, 0.14)),
						ui.Animate(microTransition()),
						style.Hover(style.Background(style.RGBA(255, 255, 255, 0.24))),
						style.Pressed(style.Scale(0.97), style.Background(style.RGBA(255, 255, 255, 0.3))),
					)
					b.Children(func() { ui.Text(t.Action) })
				}
			})
		})
	})
}
