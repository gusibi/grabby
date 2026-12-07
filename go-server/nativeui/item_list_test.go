package nativeui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestItemListDropsStaleSearchAndDuplicatePagination(t *testing.T) {
	oldStarted := make(chan struct{})
	releaseOld := make(chan struct{})
	moreStarted := make(chan struct{})
	releaseMore := make(chan struct{})
	var moreCalls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var page ItemsPage
		query := r.URL.Query()
		switch {
		case query.Get("q") == "old":
			close(oldStarted)
			select {
			case <-releaseOld:
			case <-r.Context().Done():
				return
			}
			page = ItemsPage{Items: []Item{{ID: 1}}}
		case query.Get("cursor") == "next":
			if moreCalls.Add(1) == 1 {
				close(moreStarted)
			}
			select {
			case <-releaseMore:
			case <-r.Context().Done():
				return
			}
			page = ItemsPage{Items: []Item{{ID: 2}, {ID: 3}}}
		default:
			page = ItemsPage{Items: []Item{{ID: 2}}, Cursor: "next"}
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	a := fixtureApp()
	a.view = "library"
	a.client = NewClient(server.URL)
	updates := make(chan func(), 4)
	dispatch := func(fn func()) { updates <- fn }
	waitStarted := func(started <-chan struct{}) {
		t.Helper()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("request did not start")
		}
	}
	apply := func() {
		t.Helper()
		select {
		case fn := <-updates:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("request did not complete")
		}
	}

	a.filters["library"].Query = "old"
	a.requestItemWindow("library", false, false, dispatch)
	waitStarted(oldStarted)
	a.filters["library"].Query = "new"
	a.requestItemWindow("library", false, false, dispatch)
	apply()
	close(releaseOld)
	apply()
	if items := a.currentItems(); len(items) != 1 || items[0].ID != 2 {
		t.Fatalf("old search replaced new results: %+v", items)
	}

	a.requestItemWindow("library", true, false, dispatch)
	waitStarted(moreStarted)
	a.requestItemWindow("library", true, false, dispatch)
	if got := a.listRequests["library"].version; got != 3 {
		t.Fatalf("duplicate pagination changed request version to %d", got)
	}
	close(releaseMore)
	apply()
	if items := a.currentItems(); len(items) != 2 || items[0].ID != 2 || items[1].ID != 3 {
		t.Fatalf("pagination returned duplicate or wrong items: %+v", items)
	}
}

func TestHiddenItemIsRemovedFromVisibleCaches(t *testing.T) {
	a := fixtureApp()
	a.view = "library"
	a.items = []Item{{ID: 100, Title: "Hidden"}}
	a.viewItems["library"] = a.items
	a.todayPicks = a.items
	a.readLaterItems = a.items
	a.removeItemLocally(100)
	if len(a.currentItems()) != 0 || len(a.todayPicks) != 0 || len(a.readLaterItems) != 0 {
		t.Fatal("hidden article remains in a visible list")
	}
}

func TestReadLaterShowsTotalAndCanLoadNextPage(t *testing.T) {
	a := fixtureApp()
	a.view = "readlater"
	a.stats.ReadLaterCount = 61
	items := make([]Item, itemPageSize)
	for i := range items {
		items[i] = Item{ID: int64(i + 100), Title: "Fixture"}
	}
	a.applyItemWindow("readlater", ItemsPage{Items: items, Cursor: "next"}, false)
	tester := ui.NewTester(a.View, 1180, 780)
	tester.Frame()
	total := fmt.Sprintf(trn(61, "%s item saved", "%s items saved"), "61")
	if !slices.Contains(tester.Texts(), total) || !tester.HasText(tr("Load more")) {
		t.Fatal("Read Later did not show the total and pagination")
	}
	a.applyItemWindow("readlater", ItemsPage{Items: []Item{{ID: 160, Title: "Last item"}}}, true)
	if len(a.readLaterItems) != 61 || a.viewCursors["readlater"] != "" {
		t.Fatal("Read Later did not append the last page and clear its cursor")
	}
}
