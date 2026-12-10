package nativeui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	browserRefreshInterval = 3 * time.Second
	statsRefreshInterval   = 15 * time.Second
)

// All refresh state is owned by the UI thread. Invalidation also prevents
// responses started before an item or device mutation from restoring old data.
type sidebarRefresh struct {
	next     time.Time
	inFlight bool
	failed   bool
	loaded   bool
	revision uint64
	cancel   func()
}

func (r *sidebarRefresh) invalidate() {
	r.next = time.Time{}
	r.revision++
}

func refreshSidebarData[T any](state *sidebarRefresh, interval time.Duration, update func(func()), fetch func() (T, error), apply func(T), refresh func()) {
	c := ui.Current()
	if state.cancel != nil {
		state.cancel()
	}
	remaining := state.next.Sub(c.Now())
	if state.inFlight && remaining <= 0 {
		remaining = interval
	}
	if remaining > 0 {
		state.cancel = c.After(remaining, refresh)
		return
	}
	state.next = c.Now().Add(interval)
	state.cancel = c.After(interval, refresh)
	state.inFlight = true
	revision := state.revision
	go func() {
		value, err := fetch()
		update(func() {
			state.inFlight = false
			if state.revision == revision {
				state.failed = err != nil
				if err == nil {
					state.loaded = true
					apply(value)
				}
			}
		})
	}()
}

func (a *App) refreshSidebar(update func(func())) {
	a.sidebarDispatch = update
	refresh := func() { a.refreshSidebar(update) }
	refreshSidebarData(&a.browserRefresh, browserRefreshInterval, update, a.client.browsers, func(b BrowserList) {
		a.browsers = b.Browsers
		if a.browsers == nil {
			a.browsers = []Browser{}
		}
		a.syncBrowserHealth()
	}, refresh)
	refreshSidebarData(&a.statsRefresh, statsRefreshInterval, update, a.client.stats, func(stats Stats) {
		a.stats = stats
	}, refresh)
}
