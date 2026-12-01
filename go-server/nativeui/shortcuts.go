package nativeui

import "github.com/egoist/mygo/ui"

// shortcutViews is the sidebar order, reached with Cmd/Ctrl+1..9.
var shortcutViews = []string{
	"today", "library", "sources", "news", "ai",
	"daily", "devices", "apihub", "settings",
}

var shortcutViewKeys = []ui.Key{
	ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5,
	ui.Key6, ui.Key7, ui.Key8, ui.Key9,
}

// bindShortcuts installs the window-level keys a desktop app is expected to
// answer: Cmd+F search, Cmd+R refresh, Cmd+1..9 navigation, and Escape to
// leave the reader or a chat. They work wherever the focus is, except inside
// a dialog, which comes first as the window's own controls do.
func (a *App) bindShortcuts(c *ui.Context) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyF, func() { a.shortcutFocusSearch() })
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, func() { a.shortcutRefresh() })
	for i, view := range shortcutViews {
		view := view
		c.OnWindowShortcut(ui.Cmd, shortcutViewKeys[i], func() { a.shortcutGo(view) })
	}
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.shortcutEscape() })
}

func (a *App) shortcutGo(view string) {
	if a.win == nil {
		a.navigate(view)
		return
	}
	a.win.Update(func() { a.navigate(view) })
}

func (a *App) shortcutFocusSearch() {
	if a.win == nil || (a.view != "today" && a.view != "library") {
		return
	}
	a.win.Update(func() { a.focusSearch = true })
}

func (a *App) shortcutRefresh() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		switch a.view {
		case "today", "library":
			a.reloadItems(a.view)
		default:
			a.reloadView(a.view)
		}
	})
}

func (a *App) shortcutEscape() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		switch {
		case a.chat.Open:
			a.chat.Open = false
			a.chat.Draft = ""
		case a.reader.Open:
			a.reader.Open = false
		}
	})
}
