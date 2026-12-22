package httpiface

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
)

func TestGetMediaServesMirroredFile(t *testing.T) {
	dir := t.TempDir()
	abs := filepath.Join(dir, "xiaohongshu", "abc", "0")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte("\x89PNG\r\n\x1a\n")
	if err := os.WriteFile(abs, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	h := &contentHandlers{deps: Dependencies{MediaDir: dir, Logger: zap.NewNop()}}
	req := httptest.NewRequest(http.MethodGet, "/api/media/xiaohongshu/abc/0", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	c.SetParamNames("*")
	c.SetParamValues("xiaohongshu/abc/0")

	if err := h.getMedia(c); err != nil {
		t.Fatalf("getMedia: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("content-type = %q", rec.Header().Get("Content-Type"))
	}
	if rec.Body.String() != string(pngBytes) {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestGetMediaRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &contentHandlers{deps: Dependencies{MediaDir: dir, Logger: zap.NewNop()}}
	req := httptest.NewRequest(http.MethodGet, "/api/media/../secret.txt", nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	c.SetParamNames("*")
	c.SetParamValues("../secret.txt")

	if err := h.getMedia(c); err != nil {
		t.Fatalf("getMedia: %v", err)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
