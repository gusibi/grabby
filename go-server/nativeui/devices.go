package nativeui

import (
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) onlineBrowserCount() int {
	if a.browsers == nil {
		return a.health.BrowserCount
	}
	online := 0
	for _, b := range a.browsers {
		if b.Online {
			online++
		}
	}
	return online
}

func (a *App) browserConnected() bool {
	if a.browsers != nil {
		return a.onlineBrowserCount() > 0
	}
	return a.health.BrowserConnected || a.health.BrowserCount > 0
}

func (a *App) syncBrowserHealth() {
	online := a.onlineBrowserCount()
	a.health.BrowserCount = online
	a.health.BrowserConnected = online > 0
}

func (a *App) applyLocalBrowserAction(action, connID string) {
	switch action {
	case "kick":
		for i := range a.browsers {
			if a.browsers[i].ConnID == connID {
				a.browsers[i].Online = false
			}
		}
	case "ban":
		for i := range a.browsers {
			if a.browsers[i].ConnID == connID {
				a.browsers[i].Online = false
				a.browsers[i].Banned = true
			}
		}
	case "unban":
		for i := range a.browsers {
			if a.browsers[i].ConnID == connID {
				a.browsers[i].Banned = false
			}
		}
	case "pause":
		for i := range a.browsers {
			if a.browsers[i].ConnID == connID {
				a.browsers[i].Online = false
				a.browsers[i].Paused = true
			}
		}
	case "resume":
		for i := range a.browsers {
			if a.browsers[i].ConnID == connID {
				a.browsers[i].Paused = false
			}
		}
	case "delete":
		a.browsers = slices.DeleteFunc(a.browsers, func(device Browser) bool {
			return device.ConnID == connID
		})
	}
	a.syncBrowserHealth()
	a.invalidateView()
}

func (a *App) performBrowserAction(action, connID, toastText string) error {
	if err := a.client.browserAction(action, connID); err != nil {
		return err
	}
	if a.win != nil {
		a.post(func() {
			a.applyLocalBrowserAction(action, connID)
			a.browserRefresh.invalidate()
			if toastText != "" {
				a.toasts = append(a.toasts, toastMsg{Text: toastText})
			}
		})
	} else {
		a.applyLocalBrowserAction(action, connID)
	}
	return nil
}

func (a *App) devicesView() ui.Element {
	return ui.ScrollView().TrackScroll(a.scrollState("page:devices")).Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(24, 30), s.Gap(16)).Children(func() {
			a.errorBanner()

			ui.Row().Style(s.Padding(15, 17), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(14), s.Gap(12), s.Align(s.Center)).Children(func() {
				online := a.onlineBrowserCount()
				connected := a.browserConnected()
				dot := s.Palette.Danger
				if connected {
					dot = s.Palette.Success
				}
				ui.Box().Style(s.Width(9), s.Height(9), s.Radius(5), s.Background(dot))
				ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
					label := tr("No extension connected")
					if connected {
						label = tr("Extension connected")
					}
					ui.Text(label).Style(s.FontSize(14), s.FontWeight(650))
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Textf(tr("%d registered · %d online"), len(a.browsers), online).
							Style(s.FontSize(11), s.TextColor(textSoft()))
						if port := a.port(); port > 0 {
							ui.Box().Style(s.Width(3), s.Height(3), s.Radius(2), s.Background(s.Palette.TextMuted))
							ui.Textf(tr("Service: ws://localhost:%d/ws_browser"), port).
								Style(s.FontSize(11), s.TextColor(textSoft()), s.Font("monospace"), s.MaxLines(1))
						}
					})
				})
			})

			ui.Text(tr("Registered browsers")).Style(s.FontSize(17), s.FontWeight(650), s.LetterSpacing(-0.3))
			if len(a.browsers) == 0 {
				flatPanel(func() {
					a.connectionHelp()
				})
			} else {
				flatPanel(func() {
					for i, b := range a.browsers {
						if i > 0 {
							ui.Divider()
						}
						a.deviceRow(b)
					}
				})
				ui.Column().Style(s.Padding(18, 20), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(14), s.Gap(12)).Children(func() {
					ui.Text(tr("Connections & routing")).Style(s.FontSize(15.5), s.FontWeight(650), s.LetterSpacing(-0.2))
					hint(tr("The extension connects to Grabby on this computer automatically — no address to copy. With several browsers online, captures use the first one unless the request names a browser."))
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						quietButton(tr("Open the Chrome Web Store")).OnClick(a.action(func() {
							_ = mygo.Shell.OpenExternal(chromeStoreURL)
						}))
						quietButton(tr("Check again")).OnClick(a.action(a.checkBrowserConnection))
					})
					if a.desktop.APIToken != "" {
						keyValue("Token", tr("Enabled (the extension and CLI must send it)"))
					}
				})
			}
		})
	})
}

func (a *App) deviceRow(b Browser) {
	ui.Row().Style(s.Padding(12, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
		dot := s.Palette.Danger
		state := tr("Offline")
		if b.Online {
			dot = s.Palette.Success
			state = tr("Online")
		}
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(dot))
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Text(orDefault(b.Name, tr("Unnamed browser"))).Style(s.FontSize(13.5), s.FontWeight(650))
				if !b.Online {
					softChip(state)
				}
				if b.Paused {
					softChip(tr("Paused browser"))
				}
				if b.Banned {
					dangerChip(tr("Blocked"))
				}
			})
			ui.Text(b.ConnID).Style(s.FontSize(10.5), s.TextColor(textSoft()), s.Font("monospace"), s.MaxLines(1))
		})
		if b.Online {
			quietButton(tr("Disconnect")).Style(s.FontSize(11)).OnClick(a.action(func() {
				a.runAsync("", func() error { return a.performBrowserAction("kick", b.ConnID, tr("Disconnected")) })
			}))
		}
		if b.Paused {
			quietButton(tr("Resume")).Style(s.FontSize(11)).OnClick(a.action(func() {
				a.runAsync("", func() error { return a.performBrowserAction("resume", b.ConnID, tr("Browser resumed")) })
			}))
		} else if !b.Banned {
			quietButton(tr("Pause")).Style(s.FontSize(11)).OnClick(a.action(func() {
				a.runAsync("", func() error { return a.performBrowserAction("pause", b.ConnID, tr("Browser paused")) })
			}))
		}
		if b.Banned {
			quietButton(tr("Unblock")).Style(s.FontSize(11)).OnClick(a.action(func() {
				a.runAsync("", func() error { return a.performBrowserAction("unban", b.ConnID, tr("Unblocked")) })
			}))
		} else {
			quietButton(tr("Block")).Style(s.FontSize(11), s.TextColor(s.Palette.Danger)).OnClick(a.action(func() {
				a.ask(tr("Block browser"), tr("“%s” will not be able to register again until you unblock it.", orDefault(b.Name, b.ConnID)), tr("Block"), func() error {
					return a.performBrowserAction("ban", b.ConnID, tr("Blocked"))
				})
			}))
		}
		if !b.Online {
			quietButton(tr("Delete")).Style(s.FontSize(11), s.TextColor(s.Palette.Danger)).OnClick(a.action(func() {
				name := orDefault(b.Name, b.ConnID)
				a.ask(tr("Delete browser"), tr("This removes the registration and any block for “%s”. The extension shows up again the next time it connects.", name), tr("Delete"), func() error {
					return a.performBrowserAction("delete", b.ConnID, tr("Browser deleted"))
				})
			}))
		}
	})
}

func (a *App) connectionHelp() {
	ui.Column().Style(s.Padding(20, 22), s.Gap(10)).Children(func() {
		ui.Text(tr("No browsers connected yet")).Style(s.FontSize(16), s.FontWeight(650))
		hint(tr("Captures run in your real browser through the Chrome extension, with your signed-in sessions. Install it from the Chrome Web Store and it connects to Grabby automatically — no address to copy. Once connected, the browser appears here."))
		ui.Row().Style(s.Gap(8)).Children(func() {
			primaryButton(tr("Open the Chrome Web Store"), false).OnClick(a.action(func() {
				_ = mygo.Shell.OpenExternal(chromeStoreURL)
			}))
			quietButton(tr("Check again")).OnClick(a.action(a.checkBrowserConnection))
		})
	})
}
