package nativeui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-server/internal/config"
	"go-server/internal/domain/curation"
)

// CardStudio is the in-app card studio shown instead of leaving the app for
// the local card page in the system browser.
type CardStudio struct {
	Open        bool
	URL         string
	WorkspaceID int64
	DraftID     int64
	Title       string
}

type shellViewKey struct {
	studio bool
	lang   Language
	title  string
}

// shellKey tells the root DynamicOn when to swap between the normal workspace
// shell and the card studio. It tracks view revisions so opening/closing and
// in-studio language/title changes remount, while other invalidations leave
// the shell intact.
func (a *App) shellKey() shellViewKey {
	a.viewRevision.Get()
	if !a.cardStudio.Open {
		return shellViewKey{}
	}
	return shellViewKey{studio: true, lang: uiLanguage(), title: a.cardStudio.Title}
}

func (a *App) openCardStudio(workspaceID, draftID int64, title string) {
	if a.client == nil || workspaceID <= 0 || draftID <= 0 {
		a.notifyErr(tr("Card studio is unavailable."))
		return
	}
	url := fmt.Sprintf("%s/api/workspaces/%d/drafts/%d/cards", a.client.base, workspaceID, draftID)
	if a.win != nil {
		if err := a.ensureCardStudioWV(); err != nil {
			a.notifyErr(tr("Could not open the card studio: %s", err.Error()))
			return
		}
		if err := a.cardStudioWV.Page().LoadURL(url); err != nil {
			a.notifyErr(tr("Could not load the card studio: %s", err.Error()))
			return
		}
	}
	a.cardStudio = CardStudio{
		Open:        true,
		URL:         url,
		WorkspaceID: workspaceID,
		DraftID:     draftID,
		Title:       strings.TrimSpace(title),
	}
}

func (a *App) ensureCardStudioWV() error {
	if a.cardStudioWV != nil && !a.cardStudioWV.IsDestroyed() {
		return nil
	}
	if a.win == nil {
		return errors.New(tr("Card studio is unavailable."))
	}
	opts := mygo.WebViewOptions{
		BackgroundColor:   "light-dark(#0f1115, #0f1115)",
		ScrollToContainer: false,
	}
	if script := cardStudioPreloadScript(); script != "" {
		opts.Page.PreloadScript = script
	}
	wv, err := a.win.NewWebView(opts)
	if err != nil {
		return err
	}
	a.cardStudioWV = wv
	wv.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL == "" || strings.HasPrefix(e.URL, "about:") {
			return
		}
		if !e.UserInitiated {
			return
		}
		if a.client != nil && strings.HasPrefix(e.URL, a.client.base+"/") {
			return
		}
		e.PreventDefault()
		_ = openExternal(e.URL)
	})
	wv.Page().OnDownloadDone(func(d *mygo.Download) {
		if d.Err != nil {
			a.notifyErr(tr("PNG export failed: %s", d.Err.Error()))
			return
		}
		if d.Path != "" {
			a.notify(tr("PNG saved to %s", d.Path))
		}
	})
	return nil
}

// cardStudioPreloadScript makes the card page's same-origin fetches carry the
// desktop internal token. The WebView navigation itself is handled by the
// loopback exemption in the HTTP capability gate; subsequent fetch calls must
// still authenticate when the public HTTP API is switched off.
func cardStudioPreloadScript() string {
	token := strings.TrimSpace(os.Getenv("GRABBY_DESKTOP_INTERNAL_TOKEN"))
	if token == "" {
		return ""
	}
	header, _ := json.Marshal(config.InternalTokenHeader)
	tokenJSON, _ := json.Marshal(token)
	return fmt.Sprintf(`(() => {
  const orig = window.fetch;
  if (!orig) return;
  window.fetch = function(input, init) {
    try {
      const raw = typeof input === "string" ? input : (input && input.url) || "";
      const sameOrigin = raw.startsWith("/") || raw.startsWith(window.location.origin + "/");
      if (sameOrigin) {
        const opts = Object.assign({}, init || {});
        const headers = new Headers(opts.headers || (input && input.headers) || undefined);
        headers.set(%s, %s);
        opts.headers = headers;
        return orig.call(this, input, opts);
      }
    } catch (_) {}
    return orig.apply(this, arguments);
  };
})();`, header, tokenJSON)
}

func (a *App) reloadCardStudio() {
	if !a.cardStudio.Open || a.cardStudio.URL == "" || a.win == nil {
		return
	}
	if err := a.ensureCardStudioWV(); err != nil {
		a.notifyErr(tr("Could not load the card studio: %s", err.Error()))
		return
	}
	if err := a.cardStudioWV.Page().LoadURL(a.cardStudio.URL); err != nil {
		a.notifyErr(tr("Could not load the card studio: %s", err.Error()))
	}
}

func (a *App) closeCardStudio() {
	if !a.cardStudio.Open {
		return
	}
	workspaceID, draftID := a.cardStudio.WorkspaceID, a.cardStudio.DraftID
	a.cardStudio = CardStudio{}
	if workspaceID > 0 && draftID > 0 {
		a.refreshDraftAfterCardStudio(workspaceID, draftID)
	}
}

// refreshDraftAfterCardStudio reloads the edited draft into the native
// workspace model after the studio saves through its own HTTP page. Only the
// open draft is replaced, preserving unsaved edits and selections elsewhere.
func (a *App) refreshDraftAfterCardStudio(workspaceID, draftID int64) {
	if a.client == nil || workspaceID <= 0 || draftID <= 0 {
		return
	}
	seq := a.desk.seq
	path := fmt.Sprintf("/api/workspaces/%d/results", workspaceID)
	go func() {
		var latest []curation.Result
		if err := a.client.get(path, &latest); err != nil {
			return
		}
		a.post(func() {
			d := &a.desk
			if d.seq != seq || d.active.ID != workspaceID {
				return
			}
			var remote *curation.Result
			for i := range latest {
				if latest[i].ID == draftID {
					remote = &latest[i]
					break
				}
			}
			if remote == nil {
				return
			}
			for i := range d.results {
				local := &d.results[i]
				if local.ID != draftID {
					continue
				}
				if st := d.saves[draftID]; st != nil && (st.pending || st.saving || st.failed) {
					return
				}
				if local.Revision > remote.Revision {
					return
				}
				if local.Revision == remote.Revision && local.Title == remote.Title && local.Draft == remote.Draft && local.Link == remote.Link && len(local.SentenceRefs) == len(remote.SentenceRefs) {
					return
				}
				*local = *remote
				if d.docs != nil {
					delete(d.docs, draftID)
				}
				if d.cards != nil {
					delete(d.cards, draftID)
				}
				if st := d.saves[draftID]; st != nil {
					st.link = remote.Link
				}
				return
			}
		})
	}()
}

func studioBarButton(label string) ui.Element {
	b := ui.ButtonBase().Style(
		s.Padding(6, 11),
		s.Radius(8),
		s.FontSize(12),
		s.FontWeight(600),
		s.TextColor(s.Hex("#e8edf6")),
		s.Background(s.Hex("#161b25")),
		s.BorderWidth(1),
		s.BorderColor(s.Hex("#283143")),
		s.Hover(s.Background(s.Hex("#1d2432"))),
		s.Pressed(s.Background(s.Hex("#121720"))),
	)
	b.Children(func() { ui.Text(label) })
	return b
}

func (a *App) cardStudioPage(title string) {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#0b0d12"))).Children(func() {
		ui.Row().DragWindow().Style(
			s.NoShrink(true),
			s.Gap(8),
			s.Align(s.Center),
			s.Background(s.Hex("#0f1219")),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Hex("#1e2533")),
			s.Dynamic(func() s.Attr {
				b := bar.Get()
				height := b.Height
				if height < 48 {
					height = 48
				}
				left := b.Left + 8
				if left < 14 {
					left = 14
				}
				right := b.Right + 8
				if right < 14 {
					right = 14
				}
				return s.Of(s.Height(height), s.Padding(0, right, 0, left))
			}),
		).Children(func() {
			studioBarButton("← " + tr("Back to workspace")).
				Tooltip(tr("Close the card studio and return to the workspace.")).
				OnClick(a.action(a.closeCardStudio))
			ui.Text(tr("Card studio / PNG")).Style(s.FontSize(13), s.FontWeight(650), s.TextColor(s.Hex("#edf1f8")), s.MaxLines(1))
			if title != "" {
				ui.Text("· "+truncate(title, 42)).Style(s.FontSize(12), s.TextColor(s.Hex("#8d98ac")), s.MaxLines(1), s.MinWidth(0))
			}
			ui.Spacer().Style(s.Grow(1))
			studioBarButton(tr("Reload")).
				Tooltip(tr("Reload the card studio page.")).
				OnClick(a.action(func() { a.reloadCardStudio() }))
		})
		if a.cardStudioWV != nil {
			ui.WebView(a.cardStudioWV).Style(s.Grow(1))
		} else {
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				ui.Spinner()
				ui.Text(tr("Loading the card studio…")).Style(s.FontSize(12), s.TextColor(s.Hex("#939db0")))
			})
		}
	})
}
