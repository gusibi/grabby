package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// palette restores the desktop app's original identity: white paper, ink text,
// a red signal, and the same grays as the previous UI's stylesheet.
func themeFor(dark bool) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
		t.Dark = true
		t.Background = s.Hex("#1c1c1e")
		t.Surface = s.Hex("#2c2c2e")
		t.SurfaceHover = s.Hex("#333335")
		t.SurfacePressed = s.Hex("#3a3a3c")
		t.Border = s.Hex("#3a3a3d")
		t.Text = s.Hex("#f5f5f7")
		t.TextMuted = s.Hex("#a1a1a6")
		t.Accent = s.Hex("#ff453a")
		t.AccentHover = s.Hex("#ff6b61")
		t.AccentPressed = s.Hex("#e0352b")
		t.AccentText = s.Hex("#ffffff")
		t.Selection = s.Hex("#ff453a").Alpha(0.25)
		t.Danger = s.Hex("#ff6961")
		t.Warning = s.Hex("#e9be68")
		t.Success = s.Hex("#6fcf97")
		t.Scrollbar = s.Hex("#48484a")
	} else {
		t.Background = s.Hex("#ffffff")
		t.Surface = s.Hex("#ffffff")
		t.SurfaceHover = s.Hex("#f4f4f6")
		t.SurfacePressed = s.Hex("#eaeaee")
		t.Border = s.Hex("#e7e7ec")
		t.Text = s.Hex("#1d1d1f")
		t.TextMuted = s.Hex("#6e6e73")
		t.Accent = s.Hex("#fa2d48")
		t.AccentHover = s.Hex("#ff4a61")
		t.AccentPressed = s.Hex("#e01f39")
		t.AccentText = s.Hex("#ffffff")
		t.Selection = s.Hex("#fa2d48").Alpha(0.18)
		t.Danger = s.Hex("#d70015")
		t.Warning = s.Hex("#b26a00")
		t.Success = s.Hex("#30a46c")
		t.Scrollbar = s.Hex("#d6d6db")
	}
	t.Radius = 10
	t.Spacing = 4
	t.FontSize = 13
	t.InactiveAccent = t.Accent
	// A focus ring the color of the accent at full strength turns into a red
	// box around whatever is focused; the softer ring reads as a hint.
	t.Focus = t.Accent.Alpha(0.45)
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.TooltipDelay = 0
	return t
}

// textSoft is the muted color, used for metadata lines.
func textSoft() s.Color { return s.Palette.TextMuted }

// textFaint is the tertiary gray of sidebar section labels and footers.
func textFaint() s.Color {
	c := ui.Current()
	_ = c
	return s.Hex("#8e8e93")
}

// bgSubtle is a faint panel fill derived from the theme.
func bgSubtle() s.Color {
	c := ui.Current()
	t := c.Theme()
	if t.Dark {
		return s.Palette.SurfaceHover
	}
	return s.Hex("#f5f5f7")
}

// sidebarBg is the translucent-gray sidebar the desktop app always had.
func sidebarBg() s.Color { return s.LightDark(s.Hex("#f3f3f6"), s.Hex("#262629")) }

// canvasBg is the page behind the white cards: a paper tone just off white,
// so cards sit on something instead of dissolving into the window.
func canvasBg() s.Color { return s.LightDark(s.Hex("#f7f7f9"), s.Hex("#19191b")) }

// navActive is the gray pill behind the chosen navigation item.
func navActive() s.Color {
	return s.LightDark(s.Hex("#000000").Alpha(0.07), s.Hex("#ffffff").Alpha(0.10))
}
