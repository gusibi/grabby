package nativeui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestReadStatusPatchUpdatesReaderAndCachedLists(t *testing.T) {
	a := fixtureApp()
	item := Item{ID: 42, ReadStatus: 2}
	a.items = []Item{item}
	a.viewItems["library"] = []Item{item}
	a.readLaterItems = []Item{item}
	a.reader.Item = &item

	a.patchItemStatus(item.ID, 1)
	if a.items[0].ReadStatus != 1 || a.viewItems["library"][0].ReadStatus != 1 ||
		a.reader.Item.ReadStatus != 1 || len(a.readLaterItems) != 0 {
		t.Fatal("marking a saved item read left stale state in the reader, library, or Read Later")
	}
}

func TestSidebarRefreshWithoutNavigation(t *testing.T) {
	var online atomic.Bool
	var unread atomic.Int64
	var saved atomic.Int64
	unread.Store(41)
	saved.Store(70)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/browsers":
			_ = json.NewEncoder(w).Encode(BrowserList{Browsers: []Browser{
				{ConnID: "browser", Name: "Brave", Online: online.Load()},
			}})
		case "/open/api/stats":
			_ = json.NewEncoder(w).Encode(Stats{UnreadCount: int(unread.Load()), ReadLaterCount: int(saved.Load())})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	a := fixtureApp()
	a.client = NewClient(server.URL)
	a.view = "sources"
	updates := make(chan func(), 4)
	tester := ui.NewTester(func() {
		a.refreshSidebar(func(fn func()) { updates <- fn })
		a.View()
	}, 1180, 750)
	applyRequests := func(n int) {
		t.Helper()
		for range n {
			select {
			case update := <-updates:
				update()
				a.invalidateView()
			case <-time.After(2 * time.Second):
				t.Fatal("sidebar refresh did not finish")
			}
		}
		tester.Frame()
	}
	tester.Frame()
	applyRequests(2)
	if a.onlineBrowserCount() != 0 || a.browserConnected() || !slices.Contains(tester.Texts(), "41") || !slices.Contains(tester.Texts(), "70") {
		t.Fatal("initial sidebar did not show the server snapshot")
	}

	online.Store(true)
	tester.Advance(browserRefreshInterval)
	applyRequests(1)
	if a.onlineBrowserCount() != 1 || !a.browserConnected() || !a.browsers[0].Online || a.view != "sources" {
		t.Fatal("connection did not update while the RSS page stayed open")
	}

	unread.Store(40)
	saved.Store(69)
	a.patchItemStatus(42, 1)
	tester.Frame()
	applyRequests(1)
	if !slices.Contains(tester.Texts(), "40") || !slices.Contains(tester.Texts(), "69") || slices.Contains(tester.Texts(), "41") || slices.Contains(tester.Texts(), "70") {
		t.Fatalf("read mutation did not refresh sidebar counts, unread=%d later=%d text=%v", a.stats.UnreadCount, a.stats.ReadLaterCount, tester.Texts())
	}

	online.Store(false)
	tester.Advance(browserRefreshInterval)
	applyRequests(1)
	if a.browserConnected() || a.browsers[0].Online {
		t.Fatal("device remained online after disconnect")
	}

	unread.Store(38)
	tester.Advance(statsRefreshInterval)
	applyRequests(2)
	if !slices.Contains(tester.Texts(), "38") || a.view != "sources" {
		t.Fatal("background changes did not update the unread badge")
	}
}
