package httpiface

import (
	"net/http"
	"os"
	"strings"

	"github.com/labstack/echo/v4"

	"go-server/internal/infrastructure/media"
)

// getMedia streams an image mirrored by the scraper from the local media
// directory. The reader rewrites remote image URLs to this route so expired
// CDN URLs and cleartext remote loads never reach the WebView.
func (h *contentHandlers) getMedia(c echo.Context) error {
	relPath := strings.TrimPrefix(c.Param("*"), "/")
	abs, ok := media.Resolve(h.deps.MediaDir, relPath)
	if !ok {
		return detailErr(c, http.StatusNotFound, "Media not found")
	}
	f, err := os.Open(abs)
	if err != nil {
		return detailErr(c, http.StatusNotFound, "Media not found")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return detailErr(c, http.StatusNotFound, "Media not found")
	}
	c.Response().Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(c.Response(), c.Request(), "", info.ModTime(), f)
	return nil
}
