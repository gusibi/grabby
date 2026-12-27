package nativeui

import "github.com/egoist/mygo/ui"

// shortcutViews follows the sidebar's navigation order so ⌘1…⌘9 matches
// what the user sees on screen.
var shortcutViews = []string{
	"today", "library", "workspace", "readlater", "daily",
	"news", "ai", "apihub", "settings",
}

var shortcutViewKeys = []ui.Key{
	ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5,
	ui.Key6, ui.Key7, ui.Key8, ui.Key9,
}

// bindShortcuts installs the window-level keys a desktop app is expected to
// answer: Cmd+F search, Cmd+R refresh, Cmd+1..9 navigation, and Escape to
// leave the reader or a chat. They work wherever the focus is, except inside
// a dialog, which comes first as the window's own controls do.
func (a *App) bindShortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyK, a.action(func() {
		a.ensureCommandPalette().Open.Set(true)
	}))
	ui.Shortcut(ui.Cmd, ui.KeyF, a.action(func() { a.shortcutFocusSearch() }))
	ui.Shortcut(ui.Cmd, ui.KeyR, a.action(func() { a.shortcutRefresh() }))
	for i, view := range shortcutViews {
		view := view
		ui.Shortcut(ui.Cmd, shortcutViewKeys[i], a.action(func() { a.shortcutGo(view) }))
	}
	ui.Shortcut(0, ui.KeyEscape, a.action(func() { a.shortcutEscape() }))
}

// A registered shortcut consumes the key even if its callback does nothing.
// Bind these only for the lifetime of a browsing page, outside text editing.
func (a *App) bindTriageShortcuts() {
	if !a.canTriage() {
		return
	}
	// Keyboard triage in feed views (j/k navigate, o open, s star, l read later, e read, x hide).
	ui.Shortcut(0, ui.KeyJ, a.action(func() { a.shortcutTriageMove(1) }))
	ui.Shortcut(0, ui.KeyK, a.action(func() { a.shortcutTriageMove(-1) }))
	ui.Shortcut(0, ui.KeyO, a.action(func() { a.shortcutTriageAction("open") }))
	ui.Shortcut(0, ui.KeyS, a.action(func() { a.shortcutTriageAction("star") }))
	ui.Shortcut(0, ui.KeyL, a.action(func() { a.shortcutTriageAction("later") }))
	ui.Shortcut(0, ui.KeyE, a.action(func() { a.shortcutTriageAction("read") }))
	ui.Shortcut(0, ui.KeyX, a.action(func() { a.shortcutTriageAction("dislike") }))
}

func (a *App) shortcutGo(view string) {
	if a.cardStudio.Open {
		return
	}
	if a.win == nil {
		a.navigateFromSidebar(view)
		return
	}
	a.post(func() { a.navigateFromSidebar(view) })
}

func (a *App) shortcutFocusSearch() {
	if a.win == nil || (a.view != "today" && a.view != "library" && a.view != "subscriptions") {
		return
	}
	a.post(func() { a.focusSearch = true })
}

func (a *App) shortcutRefresh() {
	if a.win == nil {
		return
	}
	a.post(func() {
		if a.cardStudio.Open {
			a.reloadCardStudio()
			return
		}
		switch a.view {
		case "workspace":
			if !a.desk.busy && !a.desk.editing {
				a.loadDesk(a.desk.active.ID)
			}
		case "today", "library", "subscriptions":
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
	a.post(func() {
		switch {
		case a.cardStudio.Open:
			a.closeCardStudio()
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
	case "today", "library", "subscriptions":
		return a.currentItems()
	default:
		return nil
	}
}

func (a *App) isSelectedItem(id int64) bool {
	if a.reader.Open && a.reader.Item != nil {
		return a.reader.Item.ID == id
	}
	if a.selectedItemID != 0 {
		return a.selectedItemID == id
	}
	items := a.triageItems()
	return len(items) > 0 && items[0].ID == id
}

func (a *App) selectedTriageIndex(items []Item) int {
	if a.selectedItemID == 0 {
		return 0
	}
	for i, item := range items {
		if item.ID == a.selectedItemID {
			return i
		}
	}
	return -1
}

func (a *App) canTriage() bool {
	if a.cardStudio.Open || a.reader.Open || a.chat.Open || a.sourceDialogOpen || a.saveFeedDialogOpen {
		return false
	}
	return a.view == "today" || a.view == "library" || a.view == "subscriptions" || a.view == "readlater"
}

func (a *App) shortcutTriageMove(delta int) {
	if a.win == nil {
		return
	}
	a.post(func() {
		if !a.canTriage() {
			return
		}
		items := a.triageItems()
		if len(items) == 0 {
			return
		}
		next := a.selectedTriageIndex(items) + delta
		if next < 0 {
			next = 0
		}
		if next >= len(items) {
			next = len(items) - 1
		}
		a.selectedItemID = items[next].ID
	})
}

func (a *App) shortcutTriageAction(action string) {
	if a.win == nil {
		return
	}
	a.post(func() {
		if !a.canTriage() {
			return
		}
		items := a.triageItems()
		if len(items) == 0 {
			return
		}
		it := items[max(0, a.selectedTriageIndex(items))]
		a.selectedItemID = it.ID
		switch action {
		case "open":
			a.openReader(it)
		case "star":
			a.toggleStar(it)
		case "later":
			a.toggleReadLater(it)
		case "read":
			a.setItemReadStatus(it, 1, tr("Marked as read"))
		case "dislike":
			a.submitItemFeedback(it, "dislike")
		}
	})
}
