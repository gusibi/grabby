package nativeui

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestRunSourceWithSpaces(t *testing.T) {
	const id = "Hacker News All"
	router := echo.New()
	router.POST("/api/sources/:id/run", func(ctx echo.Context) error {
		if got := ctx.Param("id"); got != id {
			t.Errorf("source ID = %q, want %q", got, id)
		}
		return ctx.JSON(http.StatusOK, map[string]bool{"success": true})
	})
	server := httptest.NewServer(router)
	defer server.Close()
	client := NewClient(server.URL)
	if err := client.runSource(id); err != nil {
		t.Fatal(err)
	}
}
