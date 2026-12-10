package nativeui

import (
	"context"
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
}

// updateSection is the “About & updates” card. Checking, downloading, verifying
// and installing all happen without further prompts: that is the point of the
// feature, because the alternative is another unsigned DMG the user has to
// authorise in System Settings.
func (a *App) updateSection() {
	a.settingsSection(tr("About & updates"), tr("When a new version is found, Grabby downloads and verifies it, then replaces the current version and restarts — no trip through System Settings."), func() {
		keyValue(tr("Current version"), displayVersionText(updater.DisplayVersion()))

		switch {
		case a.update.busy:
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Spinner()
				ui.Text(a.update.message).Style(s.FontSize(12.5), s.TextColor(textSoft()))
			})
			if a.update.phase == "downloading" {
				ui.ProgressBar(a.update.progress).Style(s.Width(320))
			}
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
			quietButtonDisabled(label, a.update.busy).OnClick(a.action(a.checkForUpdates))
			if a.update.releaseURL != "" {
				quietButton(tr("View release notes")).Style(s.FontSize(12)).OnClick(a.action(func() {
					_ = openExternal(a.update.releaseURL)
				}))
			}
		})
		hint(tr("The download is checked against the SHA-256 in checksums.txt on the release page. If the check fails, the current version is left alone."))
	})
}

func (a *App) checkForUpdates() {
	if a.update.busy {
		return
	}
	a.update = updateState{
		busy:     true,
		phase:    "checking",
		message:  tr("Checking for updates…"),
		progress: -1,
	}
	go a.runUpdate()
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
		u.err = msg
	})
}

func (a *App) runUpdate() {
	// The overall limit is generous because international downloads can be
	// slow; a dead connection is cut off by the updater's stall timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()

	client := updater.New()
	rel, err := client.Latest(ctx)
	if err != nil {
		a.updateFailed(tr("Could not check for updates: %s", err.Error()))
		return
	}

	latest := rel.Version()
	if !rel.NewerThan(updater.Version) {
		a.setUpdate(func(u *updateState) {
			u.busy = false
			u.phase = ""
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
			u.latest = latest
			u.releaseURL = rel.HTMLURL
			u.message = tr("Version v%s is out. This is a development build, so it won't replace itself — download and install it manually.", latest)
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
		a.updateFailed(tr("Update failed: %s", err.Error()))
		return
	}

	a.setUpdate(func(u *updateState) {
		u.phase = "installing"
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
