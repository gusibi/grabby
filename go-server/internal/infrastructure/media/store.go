// Package media mirrors remote images onto local disk during scraping.
//
// Xiaohongshu (and similar CDNs) hand out short-lived signed image URLs and
// serve them over cleartext http://. The desktop reader renders content inside
// a loopback WebView, where those URLs can expire before the item is opened or
// be blocked as insecure remote content. Downloading the images at scrape time
// gives the reader stable files it can fetch from the local server instead.
package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// maxImageBytes bounds a single downloaded image so a malformed or hostile
// response cannot fill the data directory.
const maxImageBytes = 25 << 20

// MediaRoutePrefix is the HTTP path prefix under which stored files are served.
const MediaRoutePrefix = "/api/media/"

// Store writes and resolves files beneath a root directory.
type Store struct {
	root string
	hc   *http.Client
}

// NewStore creates a store rooted at root. An empty root disables storage.
func NewStore(root string) *Store {
	return &Store{
		root: strings.TrimSpace(root),
		hc:   &http.Client{Timeout: 20 * time.Second},
	}
}

// Enabled reports whether the store has a configured root directory.
func (s *Store) Enabled() bool {
	return s != nil && s.root != ""
}

// Root returns the configured root directory.
func (s *Store) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

// URLPath converts a store-relative path into the HTTP route the reader loads.
func URLPath(relPath string) string {
	return MediaRoutePrefix + strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "/")
}

// Resolve joins relPath onto root while rejecting absolute paths and traversal.
func Resolve(root, relPath string) (string, bool) {
	root = strings.TrimSpace(root)
	relPath = strings.TrimSpace(relPath)
	if root == "" || relPath == "" {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if clean == "." || clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(root, clean), true
}

// Exists reports whether relPath is a non-empty file in the store.
func (s *Store) Exists(relPath string) bool {
	if !s.Enabled() {
		return false
	}
	abs, ok := Resolve(s.root, relPath)
	if !ok {
		return false
	}
	info, err := os.Stat(abs)
	return err == nil && !info.IsDir() && info.Size() > 0
}

// Fetch downloads rawURL and atomically writes the bytes to relPath under the
// store root. headers can supply site-specific values such as Referer.
func (s *Store) Fetch(ctx context.Context, relPath, rawURL string, headers map[string]string) error {
	if !s.Enabled() {
		return fmt.Errorf("media store is not configured")
	}
	abs, ok := Resolve(s.root, relPath)
	if !ok {
		return fmt.Errorf("invalid media path %q", relPath)
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("invalid image url %q", rawURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := s.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("image fetch failed: %s", resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return fmt.Errorf("empty image response")
	}
	if len(data) > maxImageBytes {
		return fmt.Errorf("image exceeds %d bytes", maxImageBytes)
	}

	headerType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	detectedType := http.DetectContentType(data)
	if !strings.HasPrefix(detectedType, "image/") &&
		!(strings.HasPrefix(headerType, "image/") && strings.HasPrefix(detectedType, "application/octet-stream")) {
		return fmt.Errorf("response is not an image (content-type %q, detected %q)", headerType, detectedType)
	}

	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(abs), ".img-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, abs); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
