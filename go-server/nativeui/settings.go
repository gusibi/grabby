package nativeui

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-server/internal/config"
)

// settingsTabs splits the settings page into the kinds of setting it holds.
// Six cards in one scroll became hard to scan, and the model editor in
// particular deserves the whole pane.
var settingsTabs = []struct{ ID, Label string }{
	{"general", "General"},
	{"interests", "Interests & Rules"},
	{"plugins", "Data Plugins"},
	{"models", "AI Models"},
	{"reading", "Reading & Speech"},
	{"prompts", "Prompts & Digest"},
	{"security", "Security"},
	{"about", "About"},
}

func (a *App) settingsView() ui.Element {
	d := a.ensureAIDraft()
	if a.settingsTab == "" {
		a.settingsTab = settingsTabs[0].ID
	}
	// The model editor needs the catalog; loading it is a no-op once cached.
	if a.settingsTab == "models" {
		a.ensureAIModelCatalog()
	}
	labels := make([]string, len(settingsTabs))
	selected := 0
	for i, tab := range settingsTabs {
		labels[i] = tr(tab.Label)
		if tab.ID == a.settingsTab {
			selected = i
		}
	}
	return ui.Column().Style(s.Grow(1)).Children(func() {
		ui.Row().Style(s.Padding(20, 30, 4, 30), s.Align(s.Center)).Children(func() {
			segmentedInput(&selected, labels...).OnChange(a.action(func() {
				a.settingsTab = settingsTabs[selected].ID
				a.aiModelSearch = ""
			}))
		})
		ui.ScrollView().TrackScroll(a.scrollState("page:settings")).Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Padding(16, 30, 32, 30), s.Gap(16)).Children(func() {
				a.errorBanner()

				switch a.settingsTab {
				case "interests":
					a.interestsSettingsTab()

				case "plugins":
					a.pluginsSettingsTab()

				case "models":
					a.settingsSection(tr("AI Models"), tr("The active provider and model are shown at the top. Expand a profile to edit its details; save to apply changes."), func() {
						a.aiSettingsBody()
					})

				case "reading":
					a.settingsSection(tr("Reading enhancements"), tr("Full-text translation and the AI chat in the reader can use a separate model. Leave it unset to follow the main configuration."), func() {
						a.readerModelsBody()
					})
					a.ttsSection(d)
					a.asrSection(d)

				case "prompts":
					a.settingsSection(tr("Prompts"), tr("Shapes the style of per-item analysis and digest generation. Leave blank to use the built-in prompts."), func() {
						ui.Column().Style(s.Gap(6)).Children(func() {
							ui.Text(tr("Item analysis")).Style(s.FontSize(12), s.TextColor(textSoft()))
							textArea(&a.promptSystem).Placeholder(tr("Use the built-in prompt")).Style(s.Height(120), s.Font("monospace"), s.MaxWidth(640))
							ui.Text(tr("AI Digest")).Style(s.FontSize(12), s.TextColor(textSoft()))
							textArea(&a.promptDaily).Placeholder(tr("Use the built-in prompt")).Style(s.Height(120), s.Font("monospace"), s.MaxWidth(640))
							ui.Text(tr("Podcast script template")).Style(s.FontSize(12), s.TextColor(textSoft()))
							textArea(&a.promptPodcast).Placeholder("{{.Date}} {{.Time}}，欢迎收听 Grabby News {{.TypeLabel}}。\n\n{{.NewsBody}}\n\n以上就是本期全部内容，感谢收听。").Style(s.Height(120), s.Font("monospace"), s.MaxWidth(640))
							hint(tr("Variables: {{.Date}}, {{.Time}}, {{.Weekday}}, {{.TypeLabel}}, {{.Title}}, {{.NewsBody}}"))
						})
					})
					a.settingsSection(tr("Digest schedule"), tr("Generates the morning and evening digests automatically. Click “Save AI settings” to apply timing changes immediately."), func() {
						ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
							m := d.MorningReportEnabled
							switchInput(&m).OnChange(a.action(func() {
								d.MorningReportEnabled = m
							}))
							ui.Text(tr("Morning")).Style(s.FontSize(12), s.Width(50))
							textInput(&d.MorningReportTime).Style(s.Width(90), s.Font("monospace"))
						})
						ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
							e := d.EveningReportEnabled
							switchInput(&e).OnChange(a.action(func() {
								d.EveningReportEnabled = e
							}))
							ui.Text(tr("Evening")).Style(s.FontSize(12), s.Width(50))
							textInput(&d.EveningReportTime).Style(s.Width(90), s.Font("monospace"))
						})
					})
					a.r2PublishSection(d)

				case "security":
					a.settingsSection(tr("API & security"), tr("By default Grabby only listens on this machine and never asks for a token. Set one only when you expose the API to other devices."), func() {
						a.tokenPanel(fmt.Sprintf("http://localhost:%d", a.port()))
					})

				case "about":
					a.settingsSection(tr("Privacy & data"), tr("Your captures, AI analysis and digests stay on this computer by default. Content goes only to the model provider you configured, and only when you use an AI feature. Grabby has no servers of its own."), func() {
						ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
							consent := a.aiConsent
							switchInput(&consent).OnChange(a.action(func() {
								a.setAIConsent(consent)
							}))
							ui.Text(tr("Allow sending content to the AI provider")).Style(s.FontSize(12.5))
						})
						hint(tr("Turning this off also disables AI processing. Local capture and reading are unaffected; turn it back on under AI Models."))
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							quietButtonDisabled(map[bool]string{true: tr("Exporting…"), false: tr("Export all data")}[a.dataBusy], a.dataBusy).
								OnClick(a.action(func() { go a.exportAllData() }))
							ui.Spacer().Style(s.Grow(1))
							quietButtonDisabled(tr("Delete all content"), a.dataBusy).
								Style(s.TextColor(s.Palette.Danger)).
								Tooltip(tr("Permanently deletes all captured content; sources and AI settings are kept")).
								OnClick(a.action(a.wipeAllData))
						})
						hint(tr("The export includes the library, AI analysis and digests, with API keys removed. Deleting clears content and capture logs but keeps sources and AI settings."))
					})
					a.settingsSection(tr("Data & files"), tr("Sources, library and settings all live in one data folder."), func() {
						keyValue(tr("Data folder"), orDefault(a.desktop.DataDir, "—"))
						ui.Row().Style(s.Gap(8)).Children(func() {
							quietButton(tr("Export config backup")).Style(s.FontSize(12)).OnClick(a.action(func() { go a.exportConfig() }))
							quietButton(tr("Import config backup")).Style(s.FontSize(12)).OnClick(a.action(func() { go a.pickImportConfig() }))
						})
						hint(tr("Backups contain plaintext API keys, so keep them safe. Importing replaces the AI configuration in full and applies at once; sources are added or updated by ID."))
					})
					a.settingsSection(tr("Help & feedback"), tr("If something goes wrong, export a diagnostics bundle first. It includes the version, platform and redacted settings and logs — no article text or API keys."), func() {
						ui.Row().Style(s.Gap(8)).Children(func() {
							quietButton(tr("Export diagnostics")).Style(s.FontSize(12)).OnClick(a.action(func() { go a.exportDiagnostics() }))
							quietButton(tr("Report a problem")).Style(s.FontSize(12)).OnClick(a.action(func() {
								_ = mygo.Shell.OpenExternal(feedbackURL)
							}))
							quietButton(tr("Replay the setup guide")).Style(s.FontSize(12)).OnClick(a.action(func() { a.beginOnboarding() }))
						})
						hint(tr("When reporting, attach the diagnostics bundle and list the steps to reproduce."))
					})
					a.settingsSection(tr("Keyboard shortcuts"), tr("Work anywhere in the window, outside text fields."), func() {
						rows := [][2]string{
							{"⌘K", tr("Open the command palette")},
							{"⌘F", tr("Search")},
							{"⌘R", tr("Refresh this page")},
							{"⌘1 … ⌘9", tr("Switch pages: Today, Library, Workspace, Read Later, AI Digest, Capture, AI Analysis, API Access, Settings")},
							{"J / K", tr("Move to the next / previous item")},
							{"O / E", tr("Open the selected item / mark it read")},
							{"S / L / X", tr("Star / save for later / hide from stream")},
							{"Esc", tr("Close a dialog / go back to the list")},
						}
						for _, row := range rows {
							ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
								ui.Text(row[0]).Style(s.FontSize(11.5), s.Font("monospace"), s.Width(96))
								ui.Text(row[1]).Style(s.FontSize(12), s.TextColor(textSoft()))
							})
						}
					})
					a.updateSection()

				default:
					a.settingsSection(tr("Interface"), tr("Interface language. Automatic follows your system language; changes apply immediately."), func() {
						langs := []struct {
							id    Language
							label string
						}{
							{LanguageAuto, tr("Automatic")},
							{LanguageZH, "简体中文"},
							{LanguageEN, "English"},
						}
						labels := make([]string, len(langs))
						idx := 0
						for i, l := range langs {
							labels[i] = l.label
							if l.id == a.langPref {
								idx = i
							}
						}
						segmentedInput(&idx, labels...).OnChange(a.action(func() {
							a.changeLanguage(langs[idx].id)
						}))
					})
					a.browserTimeoutSection()
					a.fxEmbedSection()
					a.retentionSection()
					a.settingsSection(tr("Service status"), tr("HTTP, WebSocket and MCP start with the app. Closing the window keeps it in the tray; quit from the tray to stop the server."), func() {
						status := tr("Running")
						if a.health.Status != "" && a.health.Status != "ok" {
							status = a.health.Status
						}
						keyValue(tr("Service"), status)
						keyValue(tr("Listening on"), fmt.Sprintf("%s:%d", orDefault(a.desktop.Host, "127.0.0.1"), a.port()))
						keyValue(tr("Browsers"), fmt.Sprintf(tr("%d registered · %s"), len(a.browsers), map[bool]string{true: tr("extension connected"), false: tr("extension not connected")}[a.health.BrowserConnected]))
						keyValue(tr("Data folder"), orDefault(a.desktop.DataDir, "—"))
						keyValue(tr("Log file"), defaultLogPath())
						ui.Row().Style(s.Gap(8)).Children(func() {
							quietButton(tr("Open data folder")).Style(s.FontSize(12)).OnClick(a.action(func() {
								if a.desktop.DataDir != "" {
									_ = openPath(a.desktop.DataDir)
								}
							}))
							quietButton(tr("Open log folder")).Style(s.FontSize(12)).OnClick(a.action(func() {
								_ = openPath(filepath.Dir(defaultLogPath()))
							}))
						})
					})
				}
			})
		})
	})
}

// browserTimeoutSection draws the default browser-extension WebSocket timeout
// setting (5–300s, default 30s). Changes apply immediately without restarting.
func (a *App) browserTimeoutSection() {
	if a.wsTimeoutSeconds <= 0 {
		a.wsTimeoutSeconds = config.DefaultWebsocketTimeoutSeconds
	}
	if a.wsTimeoutInput == "" {
		a.wsTimeoutInput = fmt.Sprintf("%d", a.wsTimeoutSeconds)
	}
	presets := []int{15, 30, 60, 120}
	a.settingsSection(
		tr("Default request timeout"),
		tr("Maximum time to wait for the browser extension to respond (used by MCP and WebSocket captures). Applies immediately without restarting."),
		func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				for _, sec := range presets {
					sec := sec
					label := fmt.Sprintf("%ds", sec)
					if a.wsTimeoutSeconds == sec {
						primaryButton(label, false).Style(s.FontSize(12)).OnClick(a.action(func() {
							a.saveWebsocketTimeout(sec)
						}))
					} else {
						quietButton(label).Style(s.FontSize(12)).OnClick(a.action(func() {
							a.saveWebsocketTimeout(sec)
						}))
					}
				}
				textInput(&a.wsTimeoutInput).Placeholder("30").Style(s.Width(72), s.Font("monospace"))
				ui.Text(tr("seconds")).Style(s.FontSize(12), s.TextColor(textSoft()))
				quietButton(tr("Save")).Style(s.FontSize(12)).OnClick(a.action(func() {
					parsed, err := strconv.Atoi(strings.TrimSpace(a.wsTimeoutInput))
					if err != nil {
						a.notifyErr(tr("Enter a whole number between 5 and 300 seconds."))
						return
					}
					a.saveWebsocketTimeout(parsed)
				}))
			})
			hint(tr("Range: 5–300 seconds (default 30s). Overrides WEBSOCKET_TIMEOUT in .env for the desktop app."))
		},
	)
}

func (a *App) saveWebsocketTimeout(seconds int) {
	clamped := config.ClampWebsocketTimeoutSeconds(seconds)
	a.wsTimeoutSeconds = clamped
	a.wsTimeoutInput = fmt.Sprintf("%d", clamped)
	a.saveDesktopPrefs(func(cfg *config.DesktopSettings) {
		cfg.WebsocketTimeoutSeconds = clamped
	})
	config.GetSettings().SetWebsocketTimeoutSeconds(clamped)
	a.notify(fmt.Sprintf(tr("Default timeout updated to %d seconds."), clamped))
}

// fxEmbedSection configures the free FxEmbed/FxTwitter API preference. When
// enabled, X scraping tries the API first and falls back to the browser
// extension on quota limits or failures.
func (a *App) fxEmbedSection() {
	if a.fxEmbedAPIBase == "" {
		a.fxEmbedAPIBase = config.DefaultFxEmbedAPIBase
	}
	a.settingsSection(
		tr("X / Twitter"),
		tr("Prefer the free FxEmbed (FxTwitter) API for X posts when configured; fall back to the browser extension whenever it is not configured, rate-limited, or failing."),
		func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				enabled := a.fxEmbedEnabled
				switchInput(&enabled).OnChange(a.action(func() {
					a.fxEmbedEnabled = enabled
				}))
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(tr("Use FxEmbed (free API)")).Style(s.FontSize(13), s.FontWeight(600))
						if a.fxEmbedEnabled {
							accentChip(tr("Enabled"))
						} else {
							softChip(tr("Off"))
						}
					})
					ui.Text(tr("Free FxTwitter API · no key required")).Style(s.FontSize(11.5), s.TextColor(textSoft()))
				})
			})
			ui.Column().Style(
				s.Padding(12, 14), s.Gap(8), s.Radius(10),
				s.Background(bgSubtle()), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(tr("API base URL")).Style(s.FontSize(11.5), s.FontWeight(550), s.TextColor(textSoft()))
					ui.Spacer().Style(s.Grow(1))
					quietButton(tr("Restore default")).Style(s.FontSize(11.5)).OnClick(a.action(func() {
						a.fxEmbedAPIBase = config.DefaultFxEmbedAPIBase
					}))
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					textInput(&a.fxEmbedAPIBase).Placeholder(config.DefaultFxEmbedAPIBase).
						Style(s.Font("monospace"), s.Grow(1), s.MinWidth(0))
					primaryButton(tr("Save"), false).Style(s.FontSize(12)).OnClick(a.action(func() {
						base := config.NormalizeFxEmbedAPIBase(a.fxEmbedAPIBase)
						if !validHTTPURL(base) {
							a.notifyErr(tr("Enter a valid http:// or https:// API address."))
							return
						}
						a.saveFxEmbed(a.fxEmbedEnabled, base)
					}))
				})
				hint(tr("Public endpoint: %s. Self-hosted instances work too.", config.DefaultFxEmbedAPIBase))
			})
			hint(tr("When off, rate-limited, or failing, Grabby automatically falls back to the browser extension. Home timeline and likes still use the browser extension."))
		},
	)
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

func (a *App) saveFxEmbed(enabled bool, base string) {
	base = config.NormalizeFxEmbedAPIBase(base)
	a.fxEmbedEnabled = enabled
	a.fxEmbedAPIBase = base
	a.saveDesktopPrefs(func(cfg *config.DesktopSettings) {
		cfg.FxEmbedEnabled = enabled
		cfg.FxEmbedAPIBase = base
	})
	a.notify(tr("FxEmbed settings saved."))
}

// retentionSection configures how many days of collected items and
// operational history are kept. Workspace data is always preserved.
func (a *App) retentionSection() {
	if a.retentionDays <= 0 {
		a.retentionDays = config.DefaultRetentionDays
	}
	if a.retentionInput == "" {
		a.retentionInput = fmt.Sprintf("%d", a.retentionDays)
	}
	presets := []int{10, 30, 50, 90}
	a.settingsSection(
		tr("Data retention"),
		tr("How long to keep collected items, fetch logs and caches. Workspace drafts, published posts and favorited items are always kept, together with the raw items they cite. Daily cleanup runs at 03:00 and on launch."),
		func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				for _, days := range presets {
					days := days
					label := fmt.Sprintf("%dd", days)
					if a.retentionDays == days {
						primaryButton(label, false).Style(s.FontSize(12)).OnClick(a.action(func() {
							a.saveRetentionDays(days)
						}))
					} else {
						quietButton(label).Style(s.FontSize(12)).OnClick(a.action(func() {
							a.saveRetentionDays(days)
						}))
					}
				}
				textInput(&a.retentionInput).Placeholder("30").Style(s.Width(72), s.Font("monospace"))
				ui.Text(tr("days")).Style(s.FontSize(12), s.TextColor(textSoft()))
				quietButton(tr("Save")).Style(s.FontSize(12)).OnClick(a.action(func() {
					parsed, err := strconv.Atoi(strings.TrimSpace(a.retentionInput))
					if err != nil {
						a.notifyErr(tr("Enter a whole number between 1 and 3650 days."))
						return
					}
					a.saveRetentionDays(parsed)
				}))
			})
			hint(tr("Range: 1–3650 days (default 30). Older unused recommendations are cleaned up; workspace data is never deleted."))
		},
	)
}

func (a *App) saveRetentionDays(days int) {
	clamped := config.ClampRetentionDays(days)
	a.retentionDays = clamped
	a.retentionInput = fmt.Sprintf("%d", clamped)
	a.desktop.RetentionDays = clamped
	a.saveDesktopPrefs(func(cfg *config.DesktopSettings) {
		cfg.RetentionDays = clamped
	})
	a.notify(fmt.Sprintf(tr("Retention updated to %d days."), clamped))
}

// asrSection draws the speech-to-text card: mode, endpoint, and the local
// toolchain status.
func (a *App) asrSection(d *AISettings) {
	a.settingsSection(tr("Speech-to-text (ASR)"), tr("Generates transcripts for YouTube videos and podcasts without captions. Works with a local CLI or a cloud Whisper endpoint."), func() {
		ui.Form(func() {
			ui.Field(tr("Mode"), func() {
				labels := []string{tr("Auto"), tr("Cloud"), tr("Local"), tr("Off")}
				ids := []string{"auto", "cloud", "local", "disabled"}
				cur := labels[0]
				for i, id := range ids {
					if d.ASRMode == id {
						cur = labels[i]
					}
				}
				selectInput(&cur, labels).Style(s.MaxWidth(220)).OnChange(a.action(func() {
					for i, label := range labels {
						if label == cur {
							d.ASRMode = ids[i]
						}
					}
				}))
			})
			if d.ASRMode == "" || d.ASRMode == "auto" || d.ASRMode == "cloud" {
				ui.Field("Provider", func() {
					textInput(&d.ASRProvider).Placeholder("groq / openai / custom").Style(s.MaxWidth(420))
				})
				ui.Field("Base URL", func() {
					textInput(&d.ASRBaseURL).Style(s.Font("monospace"), s.MaxWidth(420))
				})
				ui.Field("API Key", func() {
					textInput(&d.ASRAPIKey).Password(true).Style(s.MaxWidth(420))
				})
				ui.Field(tr("Model"), func() {
					textInput(&d.ASRModel).Style(s.Font("monospace"), s.MaxWidth(420))
				})
			} else if d.ASRMode == "disabled" {
				hint(tr("Transcription is off. Videos without captions will keep their summary only."))
			}
		})
		if (d.ASRMode == "" || d.ASRMode == "auto" || d.ASRMode == "local") && a.asrEnv != nil {
			ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				state := tr("Local not ready")
				if a.asrEnv.LocalReady {
					state = tr("Local ready")
				}
				if a.asrEnv.CloudReady {
					state += " · " + tr("cloud ready")
				}
				softChip(state)
				for _, name := range []string{"ffmpeg", "yt-dlp", "mlx_whisper", "whisper"} {
					ok := false
					if a.asrEnv.Tools != nil {
						ok = a.asrEnv.Tools[name].Installed
					}
					label := tr("%s not installed", name)
					if ok {
						label = tr("%s installed", name)
					}
					if ok {
						softChip(label)
					} else {
						dangerChip(label)
					}
				}
			})
		}
		if d.ASRMode == "" || d.ASRMode == "auto" || d.ASRMode == "local" {
			ui.Row().Style(s.Gap(8)).Children(func() {
				if a.asrInstalling {
					ui.Spinner()
				}
				quietButtonDisabled(tr("Install local transcription tools"), a.asrInstalling).Style(s.FontSize(12)).OnClick(a.action(func() {
					a.asrInstalling = true
					a.runAsync(tr("Transcription tools installed"), func() error {
						env, err := a.client.installASR()
						if env == nil {
							env, _ = a.client.asrEnv()
						}
						a.post(func() {
							a.asrInstalling = false
							if env != nil {
								a.asrEnv = env
							}
						})
						return err
					})
				}))
			})
		}
	})
}

// ttsSection draws the text-to-speech & daily podcast synthesis configuration card.
func (a *App) ttsSection(d *AISettings) {
	a.settingsSection(tr("Text-to-speech & Podcast (TTS)"), tr("Turns each daily digest into an MP3 podcast episode automatically. Prioritizes Xiaomi MiMo-V2.5-TTS (free API) when an API key is configured, and falls back to Edge TTS by default."), func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			enabled := d.TTSEnabled
			switchInput(&enabled).OnChange(a.action(func() {
				d.TTSEnabled = enabled
			}))
			ui.Text(tr("Auto-generate podcast audio after daily digest")).Style(s.FontSize(12.5))
		})
		ui.Form(func() {
			ui.Field(tr("TTS Provider"), func() {
				labels := []string{tr("Auto (Xiaomi MiMo → Edge)"), tr("Xiaomi MiMo TTS (Free)"), tr("Edge TTS (Free, no key)"), tr("OpenAI TTS"), tr("Custom OpenAI-compatible")}
				ids := []string{"auto", "xiaomi", "edge", "openai", "custom"}
				cur := labels[0]
				for i, id := range ids {
					if d.TTSProvider == id {
						cur = labels[i]
					}
				}
				selectInput(&cur, labels).Style(s.MaxWidth(280)).OnChange(a.action(func() {
					for i, label := range labels {
						if label == cur {
							d.TTSProvider = ids[i]
							switch d.TTSProvider {
							case "auto", "xiaomi":
								if d.TTSBaseURL == "" {
									d.TTSBaseURL = "https://api.xiaomimimo.com/v1"
								}
								if d.TTSModel == "" {
									d.TTSModel = "mimo-v2.5-tts"
								}
								if d.TTSVoice == "" || d.TTSVoice == "alloy" {
									d.TTSVoice = "mimo_default"
								}
							case "edge":
								d.TTSVoice = "zh-CN-XiaoxiaoNeural"
							case "openai":
								d.TTSBaseURL = "https://api.openai.com/v1"
								d.TTSModel = "tts-1"
								d.TTSVoice = "alloy"
							}
						}
					}
				}))
			})
			if d.TTSProvider != "edge" {
				ui.Field("Base URL", func() {
					textInput(&d.TTSBaseURL).Placeholder("https://api.xiaomimimo.com/v1").Style(s.Font("monospace"), s.MaxWidth(420))
				})
				ui.Field("API Key", func() {
					placeholder := tr("Required for Xiaomi MiMo / OpenAI")
					if d.TTSProvider == "auto" || d.TTSProvider == "xiaomi" || d.TTSProvider == "" {
						placeholder = tr("Leave blank to fall back to Edge TTS")
					}
					textInput(&d.TTSAPIKey).Password(true).Placeholder(placeholder).Style(s.MaxWidth(420))
				})
				ui.Field(tr("Model"), func() {
					textInput(&d.TTSModel).Placeholder("mimo-v2.5-tts").Style(s.Font("monospace"), s.MaxWidth(420))
				})
			}
			ui.Field(tr("Voice"), func() {
				switch d.TTSProvider {
				case "auto", "xiaomi", "":
					voices := []struct{ ID, Label string }{
						{"mimo_default", "MiMo-默认 (mimo_default)"},
						{"冰糖", "冰糖 · 中文 / 女性"},
						{"茉莉", "茉莉 · 中文 / 女性"},
						{"苏打", "苏打 · 中文 / 男性"},
						{"白桦", "白桦 · 中文 / 男性"},
						{"Mia", "Mia · 英文 / 女性"},
						{"Chloe", "Chloe · 英文 / 女性"},
						{"Milo", "Milo · 英文 / 男性"},
						{"Dean", "Dean · 英文 / 男性"},
					}
					labels := make([]string, len(voices))
					cur := voices[0].Label
					for i, v := range voices {
						labels[i] = v.Label
						if d.TTSVoice == v.ID {
							cur = v.Label
						}
					}
					selectInput(&cur, labels).Style(s.MaxWidth(280)).OnChange(a.action(func() {
						for _, v := range voices {
							if v.Label == cur {
								d.TTSVoice = v.ID
								break
							}
						}
					}))
				case "edge":
					voices := []struct{ ID, Label string }{
						{"zh-CN-XiaoxiaoNeural", "晓晓 · 中文 / 女性 (Xiaoxiao)"},
						{"zh-CN-YunxiNeural", "云希 · 中文 / 男性 (Yunxi)"},
						{"zh-CN-YunjianNeural", "云健 · 中文 / 男性播音 (Yunjian)"},
						{"zh-CN-XiaoyiNeural", "晓伊 · 中文 / 女性 (Xiaoyi)"},
						{"en-US-AriaNeural", "Aria · 英文 / 女性"},
						{"en-US-GuyNeural", "Guy · 英文 / 男性"},
					}
					labels := make([]string, len(voices))
					cur := voices[0].Label
					for i, v := range voices {
						labels[i] = v.Label
						if d.TTSVoice == v.ID {
							cur = v.Label
						}
					}
					selectInput(&cur, labels).Style(s.MaxWidth(280)).OnChange(a.action(func() {
						for _, v := range voices {
							if v.Label == cur {
								d.TTSVoice = v.ID
								break
							}
						}
					}))
				case "openai":
					voices := []string{"alloy", "echo", "fable", "onyx", "nova", "shimmer"}
					cur := voices[0]
					for _, v := range voices {
						if d.TTSVoice == v {
							cur = v
						}
					}
					selectInput(&cur, voices).Style(s.MaxWidth(220)).OnChange(a.action(func() {
						d.TTSVoice = cur
					}))
				default:
					textInput(&d.TTSVoice).Placeholder("mimo_default / alloy").Style(s.MaxWidth(420))
				}
			})
			if d.TTSProvider == "auto" || d.TTSProvider == "xiaomi" || d.TTSProvider == "" {
				ui.Field(tr("Style Prompt"), func() {
					textInput(&d.TTSStylePrompt).Placeholder(tr("Optional tone/style instruction for Xiaomi MiMo TTS")).Style(s.MaxWidth(420))
				})
			}
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if a.ttsTesting {
				ui.Spinner()
			}
			label := tr("Test TTS")
			if a.ttsTesting {
				label = tr("Testing…")
			}
			quietButtonDisabled(label, a.ttsTesting).Style(s.FontSize(12)).OnClick(a.action(func() {
				snapshot := *d
				a.ttsTesting = true
				a.ttsTestMsg = ""
				a.ttsTestErr = false
				go func() {
					res, err := a.client.testTTS(&snapshot)
					a.post(func() {
						a.ttsTesting = false
						if err != nil {
							a.ttsTestErr = true
							a.ttsTestMsg = err.Error()
							a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
							return
						}
						msg := tr("TTS test succeeded · %s (%s) · %ds", res.Provider, res.Voice, res.DurationSeconds)
						a.ttsTestErr = false
						a.ttsTestMsg = msg
						a.toasts = append(a.toasts, toastMsg{Text: msg})
					})
				}()
			}))
			if a.ttsTestMsg != "" {
				if a.ttsTestErr {
					dangerChip(a.ttsTestMsg)
				} else {
					accentChip(a.ttsTestMsg)
				}
			}
		})
	})
}

// r2PublishSection configures Cloudflare R2 storage and Podcast RSS publishing.
func (a *App) r2PublishSection(d *AISettings) {
	a.settingsSection(tr("Cloudflare R2 & Podcast Publishing"), tr("Uploads daily digests (JSON + Markdown), podcast MP3 audio, site index (index.json), and Apple Podcasts RSS (podcast.xml) to Cloudflare R2."), func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			enabled := d.R2Enabled
			switchInput(&enabled).OnChange(a.action(func() {
				d.R2Enabled = enabled
			}))
			ui.Text(tr("Auto-publish digest & podcast to Cloudflare R2")).Style(s.FontSize(12.5))
		})
		if d.R2Enabled {
			ui.Form(func() {
				ui.Field("R2 Account ID", func() {
					textInput(&d.R2AccountID).Style(s.Font("monospace"), s.MaxWidth(420))
				})
				ui.Field("R2 Bucket", func() {
					textInput(&d.R2BucketName).Placeholder("grabby").Style(s.Font("monospace"), s.MaxWidth(420))
				})
				ui.Field("Access Key ID", func() {
					textInput(&d.R2AccessKeyID).Style(s.Font("monospace"), s.MaxWidth(420))
				})
				ui.Field("Secret Access Key", func() {
					textInput(&d.R2SecretAccessKey).Password(true).Style(s.MaxWidth(420))
				})
				ui.Field(tr("R2 Public URL"), func() {
					textInput(&d.R2PublicBaseURL).Placeholder("https://assets.yourdomain.com").Style(s.Font("monospace"), s.MaxWidth(420))
				})
				ui.Field(tr("Podcast Site URL"), func() {
					textInput(&d.PodcastSiteURL).Placeholder("https://daily.yourdomain.com").Style(s.Font("monospace"), s.MaxWidth(420))
				})
				ui.Field(tr("Podcast Title"), func() {
					textInput(&d.PodcastTitle).Placeholder("Grabby News 每日播客").Style(s.MaxWidth(420))
				})
				ui.Field(tr("Podcast Author"), func() {
					textInput(&d.PodcastAuthor).Placeholder("Grabby AI").Style(s.MaxWidth(420))
				})
			})
		} else {
			hint(tr("Turn on auto-publish above to configure R2 credentials and podcast site details."))
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if a.r2Testing {
				ui.Spinner()
			}
			label := tr("Test R2 connection")
			if a.r2Testing {
				label = tr("Testing…")
			}
			quietButtonDisabled(label, a.r2Testing).Style(s.FontSize(12)).OnClick(a.action(func() {
				snapshot := *d
				a.r2Testing = true
				a.r2TestMsg = ""
				a.r2TestErr = false
				go func() {
					err := a.client.testR2(&snapshot)
					a.post(func() {
						a.r2Testing = false
						if err != nil {
							a.r2TestErr = true
							a.r2TestMsg = err.Error()
							a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
							return
						}
						msg := tr("Cloudflare R2 connected")
						a.r2TestErr = false
						a.r2TestMsg = msg
						a.toasts = append(a.toasts, toastMsg{Text: msg})
					})
				}()
			}))
			if a.r2TestMsg != "" {
				if a.r2TestErr {
					dangerChip(a.r2TestMsg)
				} else {
					accentChip(a.r2TestMsg)
				}
			}
		})
	})
}

func (a *App) settingsSection(title, desc string, fn func()) {
	ui.Column().Children(func() {
		cardSurface(14).Children(func() {
			ui.Column().Style(s.Padding(18, 20, 14, 20), s.Gap(3), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(title).Style(s.FontSize(15.5), s.FontWeight(650), s.LetterSpacing(-0.2))
				if desc != "" {
					ui.Text(desc).Style(s.FontSize(11.5), s.TextColor(textSoft()), s.LineHeight(1.55), s.MaxWidth(720))
				}
			})
			ui.Column().Style(s.Padding(18, 20, 20, 20), s.Gap(14)).Children(fn)
		})
	})
}

func defaultLogPath() string {
	if p := os.Getenv("GRABBY_LOG_FILE"); p != "" {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		// Matches main_desktop.go's logging.SetupFileLogging path.
		return filepath.Join(home, "Library", "Logs", "Grabby", "desktop.log")
	}
	return ""
}

// exportAllData writes the complete export (database plus readable config)
// through the server, which snapshots and redacts it before sending.
func (a *App) exportAllData() {
	if a.win == nil {
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       tr("Export all data"),
		DefaultPath: fmt.Sprintf("grabby-export-%s.zip", time.Now().Format("20060102-150405")),
		Filters:     []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}},
	})
	if err != nil || path == "" {
		return
	}
	a.post(func() { a.dataBusy = true })
	defer a.post(func() { a.dataBusy = false })

	if err := a.client.exportAllTo(path); err != nil {
		a.post(func() { a.notifyErr(tr("Export failed: %s", err.Error())) })
		return
	}
	a.post(func() { a.notify(tr("Exported to %s", path)) })
}

// wipeAllData clears collected content after an explicit confirmation,
// keeping sources and the AI configuration so the app stays usable.
func (a *App) wipeAllData() {
	if a.dataBusy {
		return
	}
	a.ask(tr("Delete all content"), tr("This deletes every captured item, capture log, AI analysis, digest and workspace draft. Sources and AI settings are kept. It cannot be undone — export your data first if you want a copy."), tr("Delete"), func() error {
		a.post(func() { a.dataBusy = true })
		defer a.post(func() { a.dataBusy = false })
		if err := a.client.wipeData(); err != nil {
			return err
		}
		a.post(func() {
			a.items = nil
			a.desk = workspaceState{seq: a.desk.seq + 1}
			a.viewItems = map[string][]Item{}
			a.viewCursors = map[string]string{}
			a.loadedView = ""
			a.stats = Stats{}
			a.dailyList = nil
			a.daily = nil
			a.aiStats = AIStats{}
			a.aiUsage = nil
			a.aiCategories = nil
			a.reader.Open = false
			a.reloadView(a.view)
			a.reloadView("ai")
		})
		return nil
	})
}

func (a *App) exportConfig() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       tr("Export config backup"),
		DefaultPath: fmt.Sprintf("grabby-config-%s.json", time.Now().Format("20060102-150405")),
		Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || path == "" {
		return
	}
	raw, err := a.client.configExport()
	if err != nil {
		a.notifyErr(err.Error())
		return
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		a.notifyErr(tr("Write failed: %s", err.Error()))
		return
	}
	a.notify(tr("Exported to %s", path))
}

func (a *App) pickImportConfig() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  a.win,
		Title:   tr("Import config backup"),
		Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		a.notifyErr(tr("Read failed: %s", err.Error()))
		return
	}
	if len(raw) > 16<<20 {
		a.notifyErr(tr("That backup is too large (16 MB limit)"))
		return
	}
	a.pendingImport = raw
	a.ask(tr("Import config backup"), tr("Importing replaces the current AI configuration and takes effect at once; sources are added or updated by ID and captured content is untouched. The backup contains plaintext API keys."), tr("Import"), func() error {
		raw := a.pendingImport
		a.pendingImport = nil
		out, err := a.client.configImport(raw)
		if err != nil {
			return err
		}
		a.post(func() {
			a.aiDraft = nil
			a.reloadView("settings")
			a.reloadView("ai")
			a.reloadView("sources")
		})
		_ = out
		return nil
	})
}
