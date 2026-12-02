package nativeui

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
)

func (a *App) devicesView(c *ui.Context) ui.Element {
	return ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(24, 30).Gap(16).Children(func() {
			a.errorBanner(c)
			t := c.Theme()

			ui.Row(c).Padding(15, 17).Background(t.Surface).Border(1, t.Border).Radius(14).Gap(12).AlignItems(ui.Center).Children(func() {
				online := 0
				for _, b := range a.browsers {
					if b.Online {
						online++
					}
				}
				dot := t.Danger
				if a.health.BrowserConnected {
					dot = t.Success
				}
				ui.Box(c).Size(9, 9).Radius(5).Background(dot)
				ui.Column(c).Gap(1).Grow(1).Children(func() {
					label := tr("No extension connected")
					if a.health.BrowserConnected {
						label = tr("Extension connected")
					}
					ui.Text(c, label).FontSize(14).FontWeight(650)
					ui.Text(c, fmt.Sprintf(tr("%d registered · %d online · ws://localhost:%d/ws_browser"), len(a.browsers), online, a.port())).
						FontSize(11).TextColor(textSoft(c)).Font("monospace")
				})
			})

			ui.Text(c, tr("Registered browsers")).FontSize(17).FontWeight(650).LetterSpacing(-0.3)
			if len(a.browsers) == 0 {
				flatPanel(c, func() {
					a.connectionHelp(c)
				})
			} else {
				flatPanel(c, func() {
					for i, b := range a.browsers {
						if i > 0 {
							ui.Divider(c)
						}
						a.deviceRow(c, b)
					}
				})
				ui.Column(c).Padding(18, 20).Background(t.Surface).Border(1, t.Border).Radius(14).Gap(12).Children(func() {
					ui.Text(c, tr("Connections & routing")).FontSize(15.5).FontWeight(650).LetterSpacing(-0.2)
					hint(c, tr("The extension picks its browser by connection name. With several online, captures use the first one unless the request names a browser."))
					keyValue(c, "WebSocket", fmt.Sprintf("ws://localhost:%d/ws_browser", a.port()))
					keyValue(c, tr("Extension"), tr("Load the chrome-extension folder and enter the same address in its options."))
					if a.desktop.APIToken != "" {
						keyValue(c, "Token", tr("Enabled (the extension and CLI must send it)"))
					}
				})
			}
		})
	})
}

func (a *App) deviceRow(c *ui.Context, b Browser) {
	t := c.Theme()
	ui.Row(c).Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		dot := t.Danger
		state := tr("Offline")
		if b.Online {
			dot = t.Success
			state = tr("Online")
		}
		ui.Box(c).Size(8, 8).Radius(4).Background(dot)
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Text(c, orDefault(b.Name, tr("Unnamed browser"))).FontSize(13.5).FontWeight(650)
				if !b.Online {
					softChip(c, state)
				}
				if b.Banned {
					dangerChip(c, tr("Blocked"))
				}
			})
			ui.Text(c, b.ConnID).FontSize(10.5).TextColor(textSoft(c)).Font("monospace").MaxLines(1)
		})
		if b.Online {
			quietButton(c, tr("Disconnect")).FontSize(11).OnClick(func() {
				a.runAsync(tr("Disconnected"), func() error { return a.client.browserAction("kick", b.ConnID) })
			})
		}
		if b.Banned {
			quietButton(c, tr("Unblock")).FontSize(11).OnClick(func() {
				a.runAsync(tr("Unblocked"), func() error { return a.client.browserAction("unban", b.ConnID) })
			})
		} else {
			quietButton(c, tr("Block")).FontSize(11).TextColor(t.Danger).OnClick(func() {
				a.ask(tr("Block browser"), tr("“%s” will not be able to register again until you unblock it.", orDefault(b.Name, b.ConnID)), tr("Block"), func() error {
					return a.client.browserAction("ban", b.ConnID)
				})
			})
		}
		if !b.Online {
			quietButton(c, tr("Delete")).FontSize(11).TextColor(t.Danger).OnClick(func() {
				name := orDefault(b.Name, b.ConnID)
				a.ask(tr("Delete browser"), tr("This removes the registration and any block for “%s”. The extension shows up again the next time it connects.", name), tr("Delete"), func() error {
					if err := a.client.browserAction("delete", b.ConnID); err != nil {
						return err
					}
					a.win.Update(func() {
						a.browsers = slices.DeleteFunc(a.browsers, func(device Browser) bool {
							return device.ConnID == b.ConnID
						})
						switch a.loading {
						case "devices", "today", "library", "apihub":
							a.seq++
							a.loading = ""
							a.ensureData()
						}
						a.toasts = append(a.toasts, toastMsg{Text: tr("Browser deleted")})
					})
					return nil
				})
			})
		}
	})
}

func (a *App) connectionHelp(c *ui.Context) {
	ui.Column(c).Padding(20, 22).Gap(10).Children(func() {
		ui.Text(c, tr("No browsers connected yet")).FontSize(16).FontWeight(650)
		hint(c, tr("Captures run in your real browser through the Chrome extension, with your signed-in sessions. Once it connects, the browser appears here."))
		for i, step := range []string{
			tr("Open Chrome's Extensions page and turn on Developer mode."),
			tr("Choose “Load unpacked” and point it at the chrome-extension folder in this repository."),
			tr("Click the Grabby icon → Settings and enter ws://localhost:%d/ws_browser.", a.port()),
			tr("Tick “Connect automatically on startup” and save."),
		} {
			ui.Row(c).Gap(8).Children(func() {
				ui.Box(c).Size(18, 18).Radius(9).Background(c.Theme().Accent.Alpha(0.12)).Center().Children(func() {
					ui.Text(c, fmt.Sprint(i+1)).FontSize(9.5).FontWeight(700).TextColor(c.Theme().Accent)
				})
				ui.Text(c, step).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1)
			})
		}
	})
}
