package nativeui

import "time"

// Each view owns one request and cursor. An explicit reload supersedes an
// outstanding request, while background refresh and pagination wait for it.
type itemListRequest struct {
	version uint64
	busy    bool
}

func (a *App) reloadItems(view string) {
	a.requestItems(view, false, false)
}

func (a *App) loadMore(view string) {
	a.requestItems(view, true, false)
}

func (a *App) requestItems(view string, more, background bool) {
	if a.win == nil {
		return
	}
	a.requestItemWindow(view, more, background, a.post)
}

func (a *App) requestItemWindow(view string, more, background bool, update func(func())) {
	var filter Filter
	switch {
	case view == "readlater":
		filter.Mode = "read_later"
	case a.filters[view] != nil:
		filter = *a.filters[view]
	default:
		return
	}
	if view == "today" {
		filter.Since = startOfToday()
	}
	if a.listRequests == nil {
		a.listRequests = make(map[string]itemListRequest)
	}
	state := a.listRequests[view]
	if state.busy && (more || background) {
		return
	}
	cursor := ""
	if more {
		cursor = a.viewCursors[view]
		if cursor == "" {
			return
		}
	}
	want := filter.limit()
	if background {
		want = max(want, len(a.itemsForView(view)))
	}
	state.version++
	state.busy = true
	a.listRequests[view] = state
	if view != "readlater" && a.viewItems[view] == nil {
		a.viewItems[view] = []Item{}
	}

	go func() {
		page, err := a.client.itemWindow(filter, cursor, want)
		update(func() {
			if a.listRequests[view].version != state.version {
				return
			}
			state.busy = false
			a.listRequests[view] = state
			if err != nil {
				if a.view == view {
					a.listErr = err.Error()
				}
				return
			}
			a.applyItemWindow(view, page, more)
		})
	}()
}

func (a *App) itemsForView(view string) []Item {
	if view == "readlater" {
		return a.readLaterItems
	}
	return a.viewItems[view]
}

func (a *App) applyItemWindow(view string, page ItemsPage, more bool) {
	items := page.Items
	if more {
		items = appendUniqueItems(a.itemsForView(view), items)
	}
	a.viewCursors[view] = page.Next()
	if view == "readlater" {
		a.readLaterItems = items
	} else {
		a.viewItems[view] = items
		if a.view == view {
			a.items = items
			a.cursor = page.Next()
		}
	}
	if a.view == view {
		a.listErr = ""
	}
}

func appendUniqueItems(items, additions []Item) []Item {
	seen := make(map[int64]bool, len(items)+len(additions))
	for _, item := range items {
		seen[item.ID] = true
	}
	out := append([]Item(nil), items...)
	for _, item := range additions {
		if !seen[item.ID] {
			out = append(out, item)
			seen[item.ID] = true
		}
	}
	return out
}

func (c *Client) itemWindow(filter Filter, cursor string, want int) (ItemsPage, error) {
	fetch := c.items
	if filter.Mode == "quality" {
		fetch = c.qualityItems
	}
	var out ItemsPage
	for {
		previousCount := len(out.Items)
		remaining := want - previousCount
		filter.pageSize = min(200, remaining)
		page, err := fetch(filter, cursor)
		if err != nil {
			return ItemsPage{}, err
		}
		out.Items = appendUniqueItems(out.Items, page.Items)
		out.Cursor = page.Next()
		if remaining <= 200 || out.Cursor == "" || out.Cursor == cursor || len(out.Items) == previousCount {
			return out, nil
		}
		cursor = out.Cursor
	}
}

// A response may have been read before the server accepted the write.
func (a *App) refreshContentAfterWrite() {
	for view, state := range a.listRequests {
		if state.busy {
			state.busy = false
			state.version++
			a.listRequests[view] = state
		}
	}
	a.statsRefresh.invalidate()
	a.pageRefreshAt = time.Time{}
	a.pageRefreshRevision++
	a.schedulePoll()
}
