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

	// Keyboard triage in feed views (j/k navigate, o open, s star, l read later, e read, x hide).
	c.OnWindowShortcut(0, ui.KeyJ, func() { a.shortcutTriageMove(1) })
	c.OnWindowShortcut(0, ui.KeyK, func() { a.shortcutTriageMove(-1) })
	c.OnWindowShortcut(0, ui.KeyO, func() { a.shortcutTriageAction("open") })
	c.OnWindowShortcut(0, ui.KeyS, func() { a.shortcutTriageAction("star") })
	c.OnWindowShortcut(0, ui.KeyL, func() { a.shortcutTriageAction("later") })
	c.OnWindowShortcut(0, ui.KeyE, func() { a.shortcutTriageAction("read") })
	c.OnWindowShortcut(0, ui.KeyX, func() { a.shortcutTriageAction("dislike") })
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

func (a *App) triageItems() []Item {
	switch a.view {
	case "readlater":
		return a.readLaterItems
	case "today", "library":
		return a.currentItems()
	default:
		return nil
	}
}

func (a *App) isSelectedItem(id int64) bool {
	items := a.triageItems()
	if len(items) == 0 || a.selectedItemIdx < 0 || a.selectedItemIdx >= len(items) {
		return false
	}
	return items[a.selectedItemIdx].ID == id
}

func (a *App) canTriage() bool {
	if a.reader.Open || a.chat.Open || a.sourceDialogOpen || a.saveFeedDialogOpen {
		return false
	}
	return a.view == "today" || a.view == "library" || a.view == "readlater"
}

func (a *App) shortcutTriageMove(delta int) {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		if !a.canTriage() {
			return
		}
		items := a.triageItems()
		if len(items) == 0 {
			return
		}
		next := a.selectedItemIdx + delta
		if next < 0 {
			next = 0
		}
		if next >= len(items) {
			next = len(items) - 1
		}
		a.selectedItemIdx = next
	})
}

func (a *App) shortcutTriageAction(action string) {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		if !a.canTriage() {
			return
		}
		items := a.triageItems()
		if len(items) == 0 {
			return
		}
		if a.selectedItemIdx < 0 || a.selectedItemIdx >= len(items) {
			a.selectedItemIdx = 0
		}
		it := items[a.selectedItemIdx]
		switch action {
		case "open":
			a.openReader(it)
		case "star":
			a.toggleStar(it)
		case "later":
			a.toggleReadLater(it)
		case "read":
			a.runAsync(tr("Marked as read"), func() error {
				if err := a.client.markRead(it.ID, true); err != nil {
					return err
				}
				a.win.Update(func() { a.patchItemStatus(it.ID, 1) })
				return nil
			})
		case "dislike":
			a.submitItemFeedback(it, "dislike")
		}
	})
}
