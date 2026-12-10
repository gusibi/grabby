package nativeui

import (
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"go-server/internal/infrastructure/sqlite"
	httpiface "go-server/internal/interfaces/http"
)

func TestSubscriptionSidebarReadsAndMarksCurrentGroup(t *testing.T) {
	db, err := sqlite.NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const group = "all"
	moved := sqlite.Source{ID: "example-one", Name: "Example One", Category: "Old group", Type: "rss", Config: "{}"}
	other := sqlite.Source{ID: "example-two", Name: "Example Two", Category: "Other group", Type: "rss", Config: "{}"}
	for _, source := range []sqlite.Source{moved, other} {
		if err := db.InsertSource(source); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{moved.ID, other.ID, "__realtime__"} {
		itemID, err := db.InsertScrapedItem(sqlite.ScrapedItem{
			SourceID: id, Title: id, URL: "https://example.com/" + id, Category: "article",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.InsertAIAnalysis(sqlite.AIAnalysis{ItemID: itemID, AICategory: "Tech", QualityScore: 9}); err != nil {
			t.Fatal(err)
		}
	}
	moved.Category = group
	if err := db.UpdateSource(moved); err != nil {
		t.Fatal(err)
	}

	router := echo.New()
	openAPI, api := router.Group("/open/api"), router.Group("/api")
	deps := httpiface.Dependencies{DB: db, Logger: zap.NewNop()}
	httpiface.RegisterHandlers(openAPI, api, deps)
	httpiface.RegisterAIHandlers(openAPI, api, deps)
	httpiface.RegisterCurationHandlers(openAPI, api, deps)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	a := New(NewClient(server.URL))
	a.langPref = LanguageEN
	a.sources, err = a.client.sources()
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(a.View, 1280, 840)
	tester.Frame()

	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	expectItems := func(mode string, want ...string) {
		t.Helper()
		filter := *a.filters["subscriptions"]
		filter.Mode = mode
		page, err := a.client.itemWindow(filter, "", itemPageSize)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			got = append(got, it.SourceID)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", mode, got, want)
		}
	}

	if tester.HasText(moved.Name) {
		t.Fatal("source was visible in a collapsed group")
	}
	click("Expand " + group)
	click(moved.Name)
	if a.view != "subscriptions" || a.subscriptionTitle() != moved.Name {
		t.Fatalf("source did not open: view %q, title %q", a.view, a.subscriptionTitle())
	}
	expectItems("all", moved.ID)

	click(group)
	expectItems("all", moved.ID)
	expectItems("quality", moved.ID)
	updated, err := a.client.markReadBatch(*a.filters["subscriptions"], "")
	if err != nil || updated != 1 {
		t.Fatalf("mark group read updated %d items, error %v", updated, err)
	}

	click("All subscriptions")
	expectItems("all", moved.ID, other.ID)
	expectItems("unread", other.ID)
	click("Today")
	if !tester.HasText(moved.Name) {
		t.Fatal("expanded group did not stay open after navigation")
	}

	capture, err := a.client.items(Filter{SourceID: "__realtime__", Mode: "unread"}, "")
	if err != nil || len(capture.Items) != 1 {
		t.Fatalf("capture was affected by group mark-read: %v, %v", capture.Items, err)
	}
}
