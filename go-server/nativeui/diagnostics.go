package nativeui

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"go-server/internal/config"
	"go-server/internal/updater"

	"github.com/egoist/mygo"
)

const diagnosticsLogLimit = 512 << 10

// exportDiagnostics writes a zip a user can attach to a bug report: version,
// platform, health and a redacted configuration and log tail. It contains no
// item content and no credentials.
func (a *App) exportDiagnostics() {
	if a.win == nil {
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       tr("Export diagnostics"),
		DefaultPath: fmt.Sprintf("grabby-diagnostics-%s.zip", time.Now().Format("20060102-150405")),
		Filters:     []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}},
	})
	if err != nil || path == "" {
		return
	}
	if err := a.writeDiagnostics(path); err != nil {
		a.notifyErr(tr("Could not export diagnostics: %s", err.Error()))
		return
	}
	a.notify(tr("Diagnostics exported to %s", path))
}

func (a *App) writeDiagnostics(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	closeWith := func(err error) error {
		if cerr := zw.Close(); err == nil {
			err = cerr
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}

	if err := zipBytes(zw, "summary.txt", []byte(a.diagnosticsSummary())); err != nil {
		return closeWith(err)
	}

	cfg := config.LoadDesktopSettings()
	cfg.APIToken = ""
	if raw, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		if err := zipBytes(zw, "desktop-settings.redacted.json", append(raw, '\n')); err != nil {
			return closeWith(err)
		}
	}

	if raw, err := a.client.configExport(); err == nil {
		if redacted, err := redactConfigJSON(raw); err == nil {
			if err := zipBytes(zw, "config.redacted.json", redacted); err != nil {
				return closeWith(err)
			}
		}
	}

	if logPath := defaultLogPath(); logPath != "" {
		if tail, err := tailFile(logPath, diagnosticsLogLimit); err == nil && len(tail) > 0 {
			if err := zipBytes(zw, "desktop.log", tail); err != nil {
				return closeWith(err)
			}
		}
	}
	return closeWith(nil)
}

func (a *App) diagnosticsSummary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Grabby diagnostics\n")
	fmt.Fprintf(&b, "generated: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "version: %s\n", updater.DisplayVersion())
	fmt.Fprintf(&b, "os: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "go: %s\n", runtime.Version())
	fmt.Fprintf(&b, "data dir: %s\n", a.desktop.DataDir)
	fmt.Fprintf(&b, "port: %d\n", a.port())
	fmt.Fprintf(&b, "host: %s\n", a.desktop.Host)
	fmt.Fprintf(&b, "view: %s\n", a.view)
	fmt.Fprintf(&b, "layout: %d\n", a.layout)
	fmt.Fprintf(&b, "health: %s\n", a.health.Status)
	fmt.Fprintf(&b, "browser connected: %v (%d registered)\n", a.health.BrowserConnected, len(a.browsers))
	fmt.Fprintf(&b, "items: total=%d unread=%d starred=%d today=%d\n",
		a.stats.TotalCount, a.stats.UnreadCount, a.stats.StarredCount, a.stats.TodayCount)
	fmt.Fprintf(&b, "sources: %d\n", len(a.sources))
	fmt.Fprintf(&b, "error banner: %s\n", a.errText)
	return b.String()
}

// redactConfigJSON parses the configuration export and blanks every value
// whose key names a secret, so the diagnostic copy is safe to share.
func redactConfigJSON(raw []byte) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	redactSecrets(v)
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func redactSecrets(v any) {
	switch node := v.(type) {
	case map[string]any:
		for key, val := range node {
			k := strings.ToLower(key)
			if strings.Contains(k, "api_key") || strings.Contains(k, "token") || k == "password" {
				node[key] = ""
				continue
			}
			redactSecrets(val)
		}
	case []any:
		for _, item := range node {
			redactSecrets(item)
		}
	}
}

func zipBytes(zw *zip.Writer, name string, body []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

// tailFile returns the last limit bytes of path. A log tail cut mid-line is
// fine for diagnostics; the alternative is reading a log that can be huge.
func tailFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	offset := info.Size() - limit
	if offset < 0 {
		offset = 0
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}
