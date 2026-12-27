package nativeui

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"github.com/egoist/mygo/style"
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

func (a *App) apiHub() ui.Element {
	return ui.ScrollView().TrackScroll(a.scrollState("page:api")).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Padding(24, 30), style.Gap(16)).Children(func() {
			a.errorBanner()

			base := fmt.Sprintf("http://localhost:%d", a.port())

			auth := tr("No token")
			if a.desktop.TokenEnabled {
				auth = "Token"
			}
			statsBar(
				statItem{Value: base, Label: tr("Local API"), Size: 17},
				statItem{Value: fmt.Sprint(a.port()), Label: tr("Port")},
				statItem{Value: auth, Label: tr("Auth")},
				statItem{Value: fmt.Sprint(len(a.browsers)), Label: tr("Browsers")},
			)

			if a.desktop.PortShifted {
				ui.Row().Style(style.Padding(10, 14), style.Background(style.Palette.Warning.Alpha(0.1)), style.Radius(10)).Children(func() {
					ui.Text(tr("The default port was busy, so Grabby switched to %s.", fmt.Sprint(a.port()))).Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
				})
			}

			a.tokenPanel(base)

			if !a.desktop.APIEnabled {
				ui.Row().Style(style.Padding(10, 14), style.Background(style.Palette.Warning.Alpha(0.1)), style.Radius(10)).Children(func() {
					ui.Text(tr("The HTTP API service is off. CLI and curl cannot call Grabby until you turn it back on.")).Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
				})
			}

			ui.Text(tr("Public endpoints (no token)")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3))
			a.endpointTable(base, publicEndpoints)

			ui.Text(tr("Admin endpoints (no token locally, token required remotely)")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3))
			a.endpointTable(base, adminEndpoints)

			a.mcpPanel(base)
			a.quickStart(base)
		})
	})
}

func (a *App) tokenPanel(base string) {
	ui.Column().Style(style.Padding(18, 20), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(14), style.Gap(12)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text("API Token").Style(style.FontSize(15.5), style.FontWeight(650), style.LetterSpacing(-0.2), style.Grow(1))
			external := a.externalDraft
			switchInput(&external).OnChange(a.action(func() {
				a.externalDraft = external
			}))
			ui.Text(tr("Allow LAN access")).Style(style.FontSize(12), style.TextColor(textSoft()))
		})
		hint(tr("Grabby listens on 127.0.0.1 only, and local requests never need the token. To let other devices on your network call it, turn on “Allow LAN access” and set a token; some changes take effect after restarting the app."))
		ui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
			api := a.apiEnabledDraft
			switchInput(&api).OnChange(a.action(func() {
				a.apiEnabledDraft = api
			}))
			ui.Text(tr("HTTP API service")).Style(style.FontSize(12.5))
			mcp := a.mcpEnabledDraft
			switchInput(&mcp).OnChange(a.action(func() {
				a.mcpEnabledDraft = mcp
			}))
			ui.Text(tr("MCP server")).Style(style.FontSize(12.5))
		})
		hint(tr("The API service (for CLI and curl) and MCP server are independent: enable either one or both. Turning the API service off does not affect this app window."))
		ui.Row().Style(style.Gap(8), style.Align(style.End)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
				ui.Text("Token").Style(style.FontSize(11), style.TextColor(textSoft()))
				tok := a.tokenDraft
				if !a.tokenReveal {
					tok = maskToken(tok)
				}
				textInput(&tok).Style(style.Font("monospace")).ReadOnly(!a.tokenReveal)
				if a.tokenReveal {
					a.tokenDraft = tok
				}
			})
			iconButton(iconCopy, tr("Copy token")).OnClick(a.action(func() {
				a.copyText(a.tokenDraft)
			}))
			label := tr("Show")
			if a.tokenReveal {
				label = tr("Hide")
			}
			quietButton(label).Style(style.FontSize(11)).OnClick(a.action(func() { a.tokenReveal = !a.tokenReveal }))
			quietButton(tr("Generate")).Style(style.FontSize(11)).OnClick(a.action(func() {
				if a.tokenDraft == "" || a.tokenDraft == a.desktop.APIToken {
					a.tokenPrevious = a.tokenDraft
				}
				a.tokenDraft = randomToken()
				a.tokenReveal = true
			}))
			if a.tokenDraft != "" {
				quietButton(tr("Clear")).Style(style.FontSize(11)).OnClick(a.action(func() {
					a.tokenDraft = ""
					a.externalDraft = false
					a.tokenReveal = false
				}))
			}
			save := primaryButton(tr("Save"), a.settingsBusy || (a.externalDraft && a.tokenDraft == "") || (!a.apiEnabledDraft && !a.mcpEnabledDraft))
			save.OnClick(a.action(func() {
				if a.settingsBusy {
					return
				}
				a.saveDesktop()
			}))
		})
		if a.desktop.APIToken != "" && a.tokenDraft != "" && a.tokenDraft != a.desktop.APIToken {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(tr("Saving a new token disconnects existing clients using the old one.")).
					Style(style.FontSize(10.5), style.TextColor(style.Palette.Warning), style.Grow(1))
				quietButton(tr("Undo")).Style(style.FontSize(11)).OnClick(a.action(func() {
					a.tokenDraft = orDefault(a.tokenPrevious, a.desktop.APIToken)
					a.tokenPrevious = ""
					a.tokenReveal = false
				}))
			})
		}
		if a.externalDraft && a.tokenDraft == "" {
			ui.Text(tr("Set a token before allowing LAN access.")).Style(style.FontSize(10.5), style.TextColor(style.Palette.Danger))
		}
		if !a.apiEnabledDraft && !a.mcpEnabledDraft {
			ui.Text(tr("Keep at least one of the HTTP API service or MCP server enabled.")).Style(style.FontSize(10.5), style.TextColor(style.Palette.Danger))
		}
		if a.desktop.RestartRequired {
			ui.Text(tr("Settings saved. Restart the app to apply.")).Style(style.FontSize(10.5), style.TextColor(style.Palette.Warning))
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
	apiEnabled := a.apiEnabledDraft
	mcpEnabled := a.mcpEnabledDraft
	a.settingsBusy = true
	a.runAsync("", func() error {
		d, err := a.client.saveDesktopSettings(external, token, apiEnabled, mcpEnabled)
		if err != nil {
			a.post(func() { a.settingsBusy = false })
			return err
		}
		a.post(func() {
			a.settingsBusy = false
			a.desktop = d
			a.tokenDraft = d.APIToken
			a.tokenPrevious = ""
			a.externalDraft = d.ExternalEnabled
			a.apiEnabledDraft = d.APIEnabled
			a.mcpEnabledDraft = d.MCPEnabled
			a.toasts = append(a.toasts, toastMsg{Text: tr("Desktop settings saved")})
		})
		return nil
	})
}

func (a *App) endpointTable(base string, list []endpointInfo) {
	flatPanel(func() {
		for i, ep := range list {
			if i > 0 {
				ui.Divider()
			}
			ep := ep
			row := ui.Row().Style(style.Padding(10, 15), style.Gap(12), style.Align(style.Center))
			hovered := ui.NewSignal(false)
			row.OnHover(hovered.Set)
			row.Children(func() {
				methodColor := textFaint()
				if ep.Method != "GET" {
					methodColor = style.Palette.Accent
				}
				ui.Text(ep.Method).Style(style.FontSize(10.5), style.FontWeight(700), style.TextColor(methodColor), style.Width(42), style.Font("monospace"))
				ui.Text(ep.Path).Style(style.FontSize(11), style.Font("monospace"), style.Width(260), style.NoShrink(true))
				ui.Text(tr(ep.Desc)).Style(style.FontSize(11.5), style.TextColor(textSoft()), style.Grow(1), style.MaxLines(1))
				copy := iconButton(iconCopy, tr("Copy %s", ep.Path))
				copy.Style(style.Opacity(func() float32 {
					if hovered.Get() {
						return 1
					}
					return 0.45
				}))
				copy.OnClick(a.action(func() {
					a.copyText(base + ep.Path)
				}))
			})
		}
	})
}

func (a *App) mcpPanel(base string) {
	httpSnippet := fmt.Sprintf("claude mcp add --transport http grabby %s/mcp", base)
	stdioSnippet := mcpStdioSnippet()
	ui.Column().Style(style.Padding(18, 20), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(14), style.Gap(12)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			ui.Text(tr("MCP access")).Style(style.FontSize(15.5), style.FontWeight(650), style.LetterSpacing(-0.2), style.Grow(1))
			status := tr("Enabled")
			if !a.desktop.MCPEnabled {
				status = tr("Disabled")
			}
			softChip(status)
		})
		hint(tr("Grabby runs an MCP server so agents like Claude Code, Codex and Cursor can use it as a browser-automation and library tool. Connect over HTTP, or use the stdio bridge command if a client only supports stdio."))
		keyValue("Streamable", base+"/mcp")
		keyValue("SSE", base+"/mcp/sse")
		keyValue(tr("Auth"), tr("Remote access: Authorization: Bearer <API Token>"))
		if !a.desktop.MCPEnabled {
			hint(tr("The MCP server is turned off in Settings → Security → API & security. Turn it on to connect agents."))
		} else {
			ui.Text(tr("Claude Code / HTTP client")).Style(style.FontSize(11.5), style.TextColor(textSoft()))
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(httpSnippet).Style(style.Font("monospace"), style.FontSize(10.5), style.Grow(1), style.MaxLines(2)).Selectable()
				quietButton(tr("Copy")).Style(style.FontSize(11)).OnClick(a.action(func() { a.copyText(httpSnippet) }))
			})
			ui.Text(tr("Stdio-only MCP clients (JSON config)")).Style(style.FontSize(11.5), style.TextColor(textSoft()))
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(stdioSnippet).Style(style.Font("monospace"), style.FontSize(10.5), style.Grow(1), style.MaxLines(8)).Selectable()
				quietButton(tr("Copy")).Style(style.FontSize(11)).OnClick(a.action(func() { a.copyText(stdioSnippet) }))
			})
			hint(tr("The stdio bridge proxies to this running app, so keep Grabby open. Its command is this app's executable with --mcp-stdio."))
		}
	})
}

// mcpStdioSnippet is the JSON block stdio-only clients (Claude Desktop,
// Cursor, etc.) paste into their MCP configuration. The command is the
// installed app binary; the bridge it starts only forwards to the running app.
func mcpStdioSnippet() string {
	command, err := os.Executable()
	if err != nil || command == "" {
		command = "grabby-desktop"
	}
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"grabby": map[string]any{
				"command": command,
				"args":    []string{"--mcp-stdio"},
			},
		},
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return ""
	}
	return string(raw)
}

func (a *App) quickStart(base string) {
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
	ui.Column().Style(style.Padding(18, 20), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(14), style.Gap(12)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			ui.Text(tr("Quick start")).Style(style.FontSize(15.5), style.FontWeight(650), style.LetterSpacing(-0.2), style.Grow(1))
			quietButton(tr("Copy")).Style(style.FontSize(11)).OnClick(a.action(func() { a.copyText(sample) }))
			quietButton(tr("Open data folder")).Style(style.FontSize(11)).OnClick(a.action(func() {
				if a.desktop.DataDir != "" {
					_ = openPath(a.desktop.DataDir)
				}
			}))
		})
		ui.Text(sample).Style(style.Font("monospace"), style.FontSize(11)).Selectable()
	})
}
