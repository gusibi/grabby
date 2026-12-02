package nativeui

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/egoist/mygo/ui"
)

type endpointInfo struct {
	Method string
	Path   string
	Desc   string
}

var publicEndpoints = []endpointInfo{
	{"GET", "/open/api/health", "Service and browser connection status"},
	{"GET", "/open/api/stats", "Archive, unread and starred counts"},
	{"GET", "/open/api/items", "Item list (limit / cursor / q / starred)"},
	{"GET", "/open/api/items/:id", "One item with its rendered body"},
	{"GET", "/open/api/feed", "Unified multi-platform feed (news / YouTube / podcasts)"},
	{"GET", "/open/api/ai/items", "AI-picked items by quality score"},
	{"GET", "/open/api/ai/daily", "Read an AI digest by date and type"},
	{"GET", "/open/api/ai/daily/rss", "RSS feed for digests"},
}

var adminEndpoints = []endpointInfo{
	{"POST", "/api/extract", "Extract a page as Markdown in your real browser"},
	{"POST", "/api/screenshot", "Page screenshot"},
	{"POST", "/api/twitter/search", "X search"},
	{"POST", "/api/reddit/subreddit", "Reddit subreddit"},
	{"POST", "/api/xiaohongshu/search", "Xiaohongshu search"},
	{"GET", "/api/sources", "List sources"},
	{"POST", "/api/sources/:id/run", "Run a source now"},
	{"POST", "/api/ai/settings", "Save AI configuration"},
}

func (a *App) apiHub(c *ui.Context) ui.Element {
	return ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(24, 30).Gap(16).Children(func() {
			a.errorBanner(c)
			t := c.Theme()
			base := fmt.Sprintf("http://localhost:%d", a.port())

			auth := tr("No token")
			if a.desktop.TokenEnabled {
				auth = "Token"
			}
			statsBar(c,
				statItem{Value: base, Label: tr("Local API"), Size: 17},
				statItem{Value: fmt.Sprint(a.port()), Label: tr("Port")},
				statItem{Value: auth, Label: tr("Auth")},
				statItem{Value: fmt.Sprint(len(a.browsers)), Label: tr("Browsers")},
			)

			if a.desktop.PortShifted {
				ui.Row(c).Padding(10, 14).Background(t.Warning.Alpha(0.1)).Radius(10).Children(func() {
					ui.Text(c, tr("The default port was busy, so Grabby switched to %s.", fmt.Sprint(a.port()))).FontSize(11).TextColor(t.Warning)
				})
			}

			a.tokenPanel(c, base)

			ui.Text(c, tr("Public endpoints (no token)")).FontSize(17).FontWeight(650).LetterSpacing(-0.3)
			a.endpointTable(c, base, publicEndpoints)

			ui.Text(c, tr("Admin endpoints (no token locally, token required remotely)")).FontSize(17).FontWeight(650).LetterSpacing(-0.3)
			a.endpointTable(c, base, adminEndpoints)

			a.mcpPanel(c, base)
			a.quickStart(c, base)
		})
	})
}

func (a *App) tokenPanel(c *ui.Context, base string) {
	t := c.Theme()
	ui.Column(c).Padding(18, 20).Background(t.Surface).Border(1, t.Border).Radius(14).Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "API Token").FontSize(15.5).FontWeight(650).LetterSpacing(-0.2).Grow(1)
			external := a.externalDraft
			if ui.Switch(c, &external).Changed() {
				a.externalDraft = external
			}
			ui.Text(c, tr("Allow LAN access")).FontSize(12).TextColor(textSoft(c))
		})
		hint(c, tr("Grabby listens on 127.0.0.1 only, and local requests never need the token. To let other devices on your network call it, turn on “Allow LAN access” and set a token; some changes take effect after restarting the app."))
		ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "Token").FontSize(11).TextColor(textSoft(c))
				tok := a.tokenDraft
				if !a.tokenReveal {
					tok = maskToken(tok)
				}
				ui.TextInput(c, &tok).Font("monospace").ReadOnly(!a.tokenReveal)
				if a.tokenReveal {
					a.tokenDraft = tok
				}
			})
			if iconButton(c, iconCopy, tr("Copy token")).Clicked() {
				a.copyText(a.tokenDraft)
			}
			label := tr("Show")
			if a.tokenReveal {
				label = tr("Hide")
			}
			quietButton(c, label).FontSize(11).OnClick(func() { a.tokenReveal = !a.tokenReveal })
			quietButton(c, tr("Generate")).FontSize(11).OnClick(func() {
				a.tokenDraft = randomToken()
				a.tokenReveal = true
			})
			if a.tokenDraft != "" {
				quietButton(c, tr("Clear")).FontSize(11).OnClick(func() {
					a.tokenDraft = ""
					a.externalDraft = false
					a.tokenReveal = false
				})
			}
			save := primaryButton(c, tr("Save"), a.settingsBusy || (a.externalDraft && a.tokenDraft == ""))
			if save.Clicked() && !a.settingsBusy {
				a.saveDesktop()
			}
		})
		if a.externalDraft && a.tokenDraft == "" {
			ui.Text(c, tr("Set a token before allowing LAN access.")).FontSize(10.5).TextColor(t.Danger)
		}
		if a.desktop.RestartRequired {
			ui.Text(c, tr("Settings saved. Restart the app to apply.")).FontSize(10.5).TextColor(t.Warning)
		}
	})
}

func maskToken(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "••••••••"
	}
	return s[:4] + "••••••••" + s[len(s)-4:]
}

func randomToken() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

func (a *App) saveDesktop() {
	token := a.tokenDraft
	external := a.externalDraft
	a.settingsBusy = true
	a.runAsync("", func() error {
		d, err := a.client.saveDesktopSettings(external, token)
		if err != nil {
			return err
		}
		a.win.Update(func() {
			a.settingsBusy = false
			a.desktop = d
			a.tokenDraft = d.APIToken
			a.externalDraft = d.ExternalEnabled
			a.toasts = append(a.toasts, toastMsg{Text: tr("Desktop settings saved")})
		})
		return nil
	})
}

func (a *App) endpointTable(c *ui.Context, base string, list []endpointInfo) {
	t := c.Theme()
	flatPanel(c, func() {
		for i, ep := range list {
			if i > 0 {
				ui.Divider(c)
			}
			ep := ep
			row := ui.Row(c).Padding(10, 15).Gap(12).AlignItems(ui.Center)
			hovered := row.Hovered()
			row.Children(func() {
				methodColor := textFaint(c)
				if ep.Method != "GET" {
					methodColor = t.Accent
				}
				ui.Text(c, ep.Method).FontSize(10.5).FontWeight(700).TextColor(methodColor).Width(42).Font("monospace")
				ui.Text(c, ep.Path).FontSize(11).Font("monospace").Width(260).Shrink(0)
				ui.Text(c, tr(ep.Desc)).FontSize(11.5).TextColor(textSoft(c)).Grow(1).MaxLines(1)
				copy := iconButton(c, iconCopy, tr("Copy %s", ep.Path))
				if !hovered {
					copy.Opacity(0.45)
				}
				if copy.Clicked() {
					a.copyText(base + ep.Path)
				}
			})
		}
	})
}

func (a *App) mcpPanel(c *ui.Context, base string) {
	t := c.Theme()
	ui.Column(c).Padding(18, 20).Background(t.Surface).Border(1, t.Border).Radius(14).Gap(12).Children(func() {
		ui.Text(c, tr("MCP access")).FontSize(15.5).FontWeight(650).LetterSpacing(-0.2)
		hint(c, tr("The same process speaks MCP, so clients like Claude Code and Codex can use Grabby as a browser-automation and library tool."))
		keyValue(c, "Streamable", base+"/mcp")
		keyValue(c, "SSE", base+"/mcp/sse")
		keyValue(c, tr("Auth"), tr("Remote access: Authorization: Bearer <API Token>"))
	})
}

func (a *App) quickStart(c *ui.Context, base string) {
	t := c.Theme()
	sample := "curl -s " + base + "/open/api/health\n\n" +
		"curl -s -X POST " + base + "/api/extract \\\n" +
		"  -H 'Content-Type: application/json' \\\n" +
		"  -d '{\"url\":\"https://example.com/article\"}'"
	if a.desktop.TokenEnabled {
		sample = "curl -s " + base + "/open/api/health\n\n" +
			"curl -s -X POST " + base + "/api/extract \\\n" +
			"  -H 'Authorization: Bearer $GRABBY_API_TOKEN' \\\n" +
			"  -H 'Content-Type: application/json' \\\n" +
			"  -d '{\"url\":\"https://example.com/article\"}'"
	}
	ui.Column(c).Padding(18, 20).Background(t.Surface).Border(1, t.Border).Radius(14).Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Quick start")).FontSize(15.5).FontWeight(650).LetterSpacing(-0.2).Grow(1)
			quietButton(c, tr("Copy")).FontSize(11).OnClick(func() { a.copyText(sample) })
			quietButton(c, tr("Open data folder")).FontSize(11).OnClick(func() {
				if a.desktop.DataDir != "" {
					_ = openPath(a.desktop.DataDir)
				}
			})
		})
		ui.Text(c, sample).Font("monospace").FontSize(11).Selectable()
	})
}
