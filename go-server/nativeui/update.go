package nativeui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-server/internal/updater"
)

// updateState is the settings page's self-update state. It lives on App so
// progress survives the rebuild MyGo makes on every frame.
type updateState struct {
	busy       bool
	phase      string // checking, downloading, installing
	message    string
	err        string
	latest     string
	progress   float64 // 0..1; negative draws an indeterminate bar
	upToDate   bool
	releaseURL string
	available  string // a newer version found, waiting for the user's go-ahead
	cancel     func() // cancels an in-flight check or download
}

// updateSection is the “About & updates” card. Checking only reports what is
// available; downloading and restarting happens only after the user asks for
// it, and an in-flight check or download can be canceled at any time.
func (a *App) updateSection() {
	a.settingsSection(tr("About & updates"), tr("Check for a new version, then choose when to download and restart. The download is verified by SHA-256 before replacing the app."), func() {
		keyValue(tr("Current version"), displayVersionText(updater.DisplayVersion()))

		switch {
		case a.update.busy:
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Spinner()
				ui.Text(a.update.message).Style(s.FontSize(12.5), s.TextColor(textSoft()))
				if a.update.phase != "installing" && a.update.cancel != nil {
					quietButton(tr("Cancel")).Style(s.FontSize(12)).OnClick(a.action(a.cancelUpdate))
				}
			})
			if a.update.phase == "downloading" {
				ui.ProgressBar(a.update.progress).Style(s.Width(320))
			}
		case a.update.available != "":
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Text(tr("Version v%s is available", a.update.available)).Style(s.FontSize(13), s.FontWeight(600))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					primaryButton(tr("Download & install"), false).OnClick(a.action(func() { a.checkForUpdates(true) }))
					quietButton(tr("Later")).OnClick(a.action(func() {
						a.setUpdate(func(u *updateState) {
							u.available = ""
							u.message = tr("Update postponed. Check again anytime.")
						})
					}))
				})
			})
		case a.update.err != "":
			ui.Text(a.update.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.LineHeight(1.5))
		case a.update.message != "":
			ui.Text(a.update.message).Style(s.FontSize(12.5), s.TextColor(textSoft()), s.LineHeight(1.5))
		}

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			label := tr("Check for updates")
			if a.update.err != "" {
				label = tr("Retry")
			}
			quietButtonDisabled(label, a.update.busy).OnClick(a.action(func() { a.checkForUpdates(false) }))
			if a.update.releaseURL != "" {
				quietButton(tr("View release notes")).Style(s.FontSize(12)).OnClick(a.action(func() {
					_ = openExternal(a.update.releaseURL)
				}))
			}
		})
		hint(tr("The download is checked against the SHA-256 in checksums.txt on the release page. If the check fails, the current version is left alone."))
	})
}

// checkForUpdates checks for a new version. When install is false it only
// reports availability; when true it proceeds to download and restart.
func (a *App) checkForUpdates(install bool) {
	if a.update.busy {
		return
	}
	// Create the context before the goroutine starts so Cancel works from the
	// very first frame, even before the first HTTP request is made.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	a.update = updateState{
		busy:      true,
		phase:     "checking",
		message:   tr("Checking for updates…"),
		progress:  -1,
		available: "",
		err:       "",
		cancel:    cancel,
	}
	go a.runUpdate(ctx, cancel, install)
}

func (a *App) cancelUpdate() {
	if a.update.cancel != nil {
		a.update.cancel()
	}
	a.setUpdate(func(u *updateState) {
		u.busy = false
		u.phase = ""
		u.cancel = nil
		u.err = ""
		u.message = tr("Update canceled")
	})
}

// setUpdate changes update state on the UI thread. All writes to a.update
// after checkForUpdates go through here, including those from the download
// goroutine.
func (a *App) setUpdate(fn func(*updateState)) {
	if a.win == nil {
		fn(&a.update)
		return
	}
	a.post(func() { fn(&a.update) })
}

func (a *App) updateFailed(msg string) {
	a.setUpdate(func(u *updateState) {
		u.busy = false
		u.phase = ""
		u.cancel = nil
		u.err = msg
	})
}

func (a *App) runUpdate(ctx context.Context, cancel context.CancelFunc, install bool) {
	defer cancel()

	client := updater.New()
	rel, err := client.Latest(ctx)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return // cancelUpdate already drew the state
		}
		a.updateFailed(tr("Could not check for updates: %s", err.Error()))
		return
	}

	latest := rel.Version()
	if !rel.NewerThan(updater.Version) {
		a.setUpdate(func(u *updateState) {
			u.busy = false
			u.phase = ""
			u.cancel = nil
			u.upToDate = true
			u.latest = latest
			u.releaseURL = rel.HTMLURL
			u.message = tr("You're on the latest version (v%s)", updater.CurrentVersion())
		})
		return
	}

	// A source build must not replace itself with a release binary.
	if !updater.IsReleaseBuild() {
		a.setUpdate(func(u *updateState) {
			u.busy = false
			u.phase = ""
			u.cancel = nil
			u.latest = latest
			u.releaseURL = rel.HTMLURL
			u.message = tr("Version v%s is out. This is a development build, so it won't replace itself — download and install it manually.", latest)
		})
		return
	}

	if !install {
		a.setUpdate(func(u *updateState) {
			u.busy = false
			u.phase = ""
			u.cancel = nil
			u.available = latest
			u.latest = latest
			u.releaseURL = rel.HTMLURL
			u.message = ""
		})
		return
	}

	a.setUpdate(func(u *updateState) {
		u.phase = "downloading"
		u.latest = latest
		u.releaseURL = rel.HTMLURL
		u.progress = -1
		u.message = tr("Downloading v%s…", latest)
	})

	var last time.Time
	staged, err := client.Download(ctx, rel, func(done, total int64) {
		if total <= 0 {
			return
		}
		if done != total && time.Since(last) < 250*time.Millisecond {
			return
		}
		last = time.Now()
		p := float64(done) / float64(total)
		a.setUpdate(func(u *updateState) {
			u.progress = p
			u.message = tr("Downloading v%s… %s / %s (%d%%)",
				latest, formatBytes(done), formatBytes(total), int(p*100))
		})
	})
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		a.updateFailed(tr("Update failed: %s", err.Error()))
		return
	}

	a.setUpdate(func(u *updateState) {
		u.phase = "installing"
		u.cancel = nil
		u.progress = 1
		u.message = tr("Download complete. Restarting to install v%s…", latest)
	})
	// Let the window draw the final state before the process exits. The
	// detached helper waits for this process regardless, so this is purely
	// cosmetic.
	time.Sleep(1200 * time.Millisecond)

	if err := staged.Apply(); err != nil {
		_ = staged.Close()
		a.updateFailed(tr("Could not install the update: %s", err.Error()))
		return
	}
	// Quit is posted to the UI thread by MyGo; the helper swaps the files once
	// this process is gone, then reopens the app.
	mygo.App.Quit()
}

// formatBytes renders a download size for the progress line.
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n/div >= unit && exp < 3 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}
