package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

func (a *App) settingsView(c *ui.Context) ui.Element {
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
	return ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Padding(20, 30, 4, 30).AlignItems(ui.Center).Children(func() {
			if ui.Segmented(c, &selected, labels...).Changed() {
				a.settingsTab = settingsTabs[selected].ID
				a.aiModelSearch = ""
			}
		})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Grow(1).Padding(16, 30, 32, 30).Gap(16).Children(func() {
				a.errorBanner(c)

				switch a.settingsTab {
				case "interests":
					a.interestsSettingsTab(c)

				case "plugins":
					a.pluginsSettingsTab(c)

				case "models":
					a.settingsSection(c, tr("AI Models"), tr("Set up providers, models and rotation. Changes take effect as soon as you save. Usage and analysis results live on the AI Analysis page."), func() {
						a.aiSettingsBody(c)
					})

				case "reading":
					a.settingsSection(c, tr("Reading enhancements"), tr("Full-text translation and the AI chat in the reader can use a separate model. Leave it unset to follow the main configuration."), func() {
						a.readerModelsBody(c)
					})
					a.ttsSection(c, d)
					a.asrSection(c, d)

				case "prompts":
					a.settingsSection(c, tr("Prompts"), tr("Shapes the style of per-item analysis and digest generation. Leave blank to use the built-in prompts."), func() {
						ui.Column(c).Gap(6).Children(func() {
							ui.Text(c, tr("Item analysis")).FontSize(12).TextColor(textSoft(c))
							ui.TextArea(c, &a.promptSystem).Height(120).Font("monospace").Placeholder(tr("Use the built-in prompt")).MaxWidth(640)
							ui.Text(c, tr("AI Digest")).FontSize(12).TextColor(textSoft(c))
							ui.TextArea(c, &a.promptDaily).Height(120).Font("monospace").Placeholder(tr("Use the built-in prompt")).MaxWidth(640)
							ui.Text(c, tr("Podcast script template")).FontSize(12).TextColor(textSoft(c))
							ui.TextArea(c, &a.promptPodcast).Height(120).Font("monospace").Placeholder("{{.Date}} {{.Time}}，欢迎收听 Grabby News {{.TypeLabel}}。\n\n{{.NewsBody}}\n\n以上就是本期全部内容，感谢收听。").MaxWidth(640)
							hint(c, tr("Variables: {{.Date}}, {{.Time}}, {{.Weekday}}, {{.TypeLabel}}, {{.Title}}, {{.NewsBody}}"))
						})
					})
					a.settingsSection(c, tr("Digest schedule"), tr("Generates the morning and evening digests automatically. Timing changes apply after restarting the app."), func() {
						autoSave := func() { a.saveAIDraft() }
						ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
							m := d.MorningReportEnabled
							if ui.Switch(c, &m).Changed() {
								d.MorningReportEnabled = m
								autoSave()
							}
							ui.Text(c, tr("Morning")).FontSize(12).Width(50)
							ui.TextInput(c, &d.MorningReportTime).Width(90).Font("monospace")
						})
						ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
							e := d.EveningReportEnabled
							if ui.Switch(c, &e).Changed() {
								d.EveningReportEnabled = e
								autoSave()
							}
							ui.Text(c, tr("Evening")).FontSize(12).Width(50)
							ui.TextInput(c, &d.EveningReportTime).Width(90).Font("monospace")
						})
					})
					a.r2PublishSection(c, d)

				case "security":
					a.settingsSection(c, tr("API & security"), tr("By default Grabby only listens on this machine and never asks for a token. Set one only when you expose the API to other devices."), func() {
						a.tokenPanel(c, fmt.Sprintf("http://localhost:%d", a.port()))
					})

				case "about":
					a.settingsSection(c, tr("Privacy & data"), tr("Your captures, AI analysis and digests stay on this computer by default. Content goes only to the model provider you configured, and only when you use an AI feature. Grabby has no servers of its own."), func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							consent := a.aiConsent
							if ui.Switch(c, &consent).Changed() {
								a.setAIConsent(consent)
							}
							ui.Text(c, tr("Allow sending content to the AI provider")).FontSize(12.5)
						})
						hint(c, tr("Turning this off also disables AI processing. Local capture and reading are unaffected; turn it back on under AI Models."))
						ui.Row(c).Gap(8).Children(func() {
							quietButtonDisabled(c, map[bool]string{true: tr("Exporting…"), false: tr("Export all data")}[a.dataBusy], a.dataBusy).
								OnClick(func() { go a.exportAllData() })
							quietButtonDisabled(c, tr("Delete all content"), a.dataBusy).
								OnClick(a.wipeAllData)
						})
						hint(c, tr("The export includes the library, AI analysis and digests, with API keys removed. Deleting clears content and capture logs but keeps sources and AI settings."))
					})
					a.settingsSection(c, tr("Data & files"), tr("Sources, library and settings all live in one data folder."), func() {
						keyValue(c, tr("Data folder"), orDefault(a.desktop.DataDir, "—"))
						ui.Row(c).Gap(8).Children(func() {
							quietButton(c, tr("Export config backup")).FontSize(12).OnClick(func() { go a.exportConfig() })
							quietButton(c, tr("Import config backup")).FontSize(12).OnClick(func() { go a.pickImportConfig() })
						})
						hint(c, tr("Backups contain plaintext API keys, so keep them safe. Importing replaces the AI configuration in full and applies at once; sources are added or updated by ID."))
					})
					a.settingsSection(c, tr("Help & feedback"), tr("If something goes wrong, export a diagnostics bundle first. It includes the version, platform and redacted settings and logs — no article text or API keys."), func() {
						ui.Row(c).Gap(8).Children(func() {
							quietButton(c, tr("Export diagnostics")).FontSize(12).OnClick(func() { go a.exportDiagnostics() })
							quietButton(c, tr("Report a problem")).FontSize(12).OnClick(func() {
								_ = mygo.Shell.OpenExternal(feedbackURL)
							})
							quietButton(c, tr("Replay the setup guide")).FontSize(12).OnClick(func() { a.beginOnboarding() })
						})
						hint(c, tr("When reporting, attach the diagnostics bundle and list the steps to reproduce."))
					})
					a.settingsSection(c, tr("Keyboard shortcuts"), tr("Available from the menu bar and anywhere in the window."), func() {
						rows := [][2]string{
							{"⌘F", tr("Search")},
							{"⌘R", tr("Refresh this page")},
							{"⌘1 … ⌘9", tr("Switch pages: Today, Library, Sources, News, AI Analysis, Digest, Browsers, API Hub, Settings")},
							{"Esc", tr("Close a dialog / go back to the list")},
						}
						for _, row := range rows {
							ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
								ui.Text(c, row[0]).FontSize(11.5).Font("monospace").Width(96)
								ui.Text(c, row[1]).FontSize(12).TextColor(textSoft(c))
							})
						}
					})
					a.updateSection(c)

				default:
					a.settingsSection(c, tr("Interface"), tr("Interface language. Automatic follows your system language; changes apply immediately."), func() {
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
						if ui.Segmented(c, &idx, labels...).Changed() {
							a.changeLanguage(langs[idx].id)
						}
					})
					a.settingsSection(c, tr("Service status"), tr("HTTP, WebSocket and MCP start with the app. Closing the window keeps it in the tray; quit from the tray to stop the server."), func() {
						status := tr("Running")
						if a.health.Status != "" && a.health.Status != "ok" {
							status = a.health.Status
						}
						keyValue(c, tr("Service"), status)
						keyValue(c, tr("Listening on"), fmt.Sprintf("%s:%d", orDefault(a.desktop.Host, "127.0.0.1"), a.port()))
						keyValue(c, tr("Browsers"), fmt.Sprintf(tr("%d registered · %s"), len(a.browsers), map[bool]string{true: tr("extension connected"), false: tr("extension not connected")}[a.health.BrowserConnected]))
						keyValue(c, tr("Data folder"), orDefault(a.desktop.DataDir, "—"))
						keyValue(c, tr("Log file"), defaultLogPath())
						ui.Row(c).Gap(8).Children(func() {
							quietButton(c, tr("Open data folder")).FontSize(12).OnClick(func() {
								if a.desktop.DataDir != "" {
									_ = openPath(a.desktop.DataDir)
								}
							})
							quietButton(c, tr("Open log folder")).FontSize(12).OnClick(func() {
								_ = openPath(filepath.Dir(defaultLogPath()))
							})
						})
					})
				}
			})
		})
	})
}

// asrSection draws the speech-to-text card: mode, endpoint, and the local
// toolchain status.
func (a *App) asrSection(c *ui.Context, d *AISettings) {
	a.settingsSection(c, tr("Speech-to-text (ASR)"), tr("Generates transcripts for YouTube videos and podcasts without captions. Works with a local CLI or a cloud Whisper endpoint."), func() {
		ui.Form(c, func() {
			ui.Field(c, tr("Mode"), func() {
				labels := []string{tr("Auto"), tr("Cloud"), tr("Local"), tr("Off")}
				ids := []string{"auto", "cloud", "local", "disabled"}
				cur := labels[0]
				for i, id := range ids {
					if d.ASRMode == id {
						cur = labels[i]
					}
				}
				if ui.Select(c, &cur, labels).MaxWidth(220).Changed() {
					for i, label := range labels {
						if label == cur {
							d.ASRMode = ids[i]
						}
					}
				}
			})
			ui.Field(c, "Provider", func() { ui.TextInput(c, &d.ASRProvider).Placeholder("groq / openai / custom").MaxWidth(420) })
			ui.Field(c, "Base URL", func() { ui.TextInput(c, &d.ASRBaseURL).Font("monospace").MaxWidth(420) })
			ui.Field(c, "API Key", func() { ui.TextInput(c, &d.ASRAPIKey).Password().MaxWidth(420) })
			ui.Field(c, tr("Model"), func() { ui.TextInput(c, &d.ASRModel).Font("monospace").MaxWidth(420) })
		})
		if a.asrEnv != nil {
			ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				state := tr("Local not ready")
				if a.asrEnv.LocalReady {
					state = tr("Local ready")
				}
				if a.asrEnv.CloudReady {
					state += " · " + tr("cloud ready")
				}
				softChip(c, state)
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
						softChip(c, label)
					} else {
						dangerChip(c, label)
					}
				}
			})
			if cmd := a.asrEnv.InstallCommand; cmd != "" {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, cmd).Font("monospace").FontSize(10).TextColor(textSoft(c)).Grow(1).MaxLines(1)
					quietButton(c, tr("Copy command")).FontSize(12).OnClick(func() { a.copyText(cmd) })
				})
			}
		}
		ui.Row(c).Gap(8).Children(func() {
			if a.asrInstalling {
				ui.Spinner(c)
			}
			quietButtonDisabled(c, tr("Install local transcription tools"), a.asrInstalling).FontSize(12).OnClick(func() {
				a.asrInstalling = true
				a.runAsync(tr("Transcription tools installed"), func() error {
					env, err := a.client.installASR()
					if env == nil {
						env, _ = a.client.asrEnv()
					}
					a.win.Update(func() {
						a.asrInstalling = false
						if env != nil {
							a.asrEnv = env
						}
					})
					return err
				})
			})
		})
	})
}

// ttsSection draws the text-to-speech & daily podcast synthesis configuration card.
func (a *App) ttsSection(c *ui.Context, d *AISettings) {
	a.settingsSection(c, tr("Text-to-speech & Podcast (TTS)"), tr("Turns each daily digest into an MP3 podcast episode automatically. Prioritizes Xiaomi MiMo-V2.5-TTS (free API) when an API key is configured, and falls back to Edge TTS by default."), func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			enabled := d.TTSEnabled
			if ui.Switch(c, &enabled).Changed() {
				d.TTSEnabled = enabled
				a.saveAIDraft()
			}
			ui.Text(c, tr("Auto-generate podcast audio after daily digest")).FontSize(12.5)
		})
		ui.Form(c, func() {
			ui.Field(c, tr("TTS Provider"), func() {
				labels := []string{tr("Auto (Xiaomi MiMo → Edge)"), tr("Xiaomi MiMo TTS (Free)"), tr("Edge TTS (Free, no key)"), tr("OpenAI TTS"), tr("Custom OpenAI-compatible")}
				ids := []string{"auto", "xiaomi", "edge", "openai", "custom"}
				cur := labels[0]
				for i, id := range ids {
					if d.TTSProvider == id {
						cur = labels[i]
					}
				}
				if ui.Select(c, &cur, labels).MaxWidth(280).Changed() {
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
				}
			})
			ui.Field(c, "Base URL", func() {
				ui.TextInput(c, &d.TTSBaseURL).Font("monospace").Placeholder("https://api.xiaomimimo.com/v1").MaxWidth(420)
			})
			ui.Field(c, "API Key", func() {
				ui.TextInput(c, &d.TTSAPIKey).Password().Placeholder(tr("Required for Xiaomi MiMo / OpenAI; leave blank for Edge TTS")).MaxWidth(420)
			})
			ui.Field(c, tr("Model"), func() {
				ui.TextInput(c, &d.TTSModel).Font("monospace").Placeholder("mimo-v2.5-tts").MaxWidth(420)
			})
			ui.Field(c, tr("Voice"), func() {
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
					if ui.Select(c, &cur, labels).MaxWidth(280).Changed() {
						for _, v := range voices {
							if v.Label == cur {
								d.TTSVoice = v.ID
								break
							}
						}
					}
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
					if ui.Select(c, &cur, labels).MaxWidth(280).Changed() {
						for _, v := range voices {
							if v.Label == cur {
								d.TTSVoice = v.ID
								break
							}
						}
					}
				case "openai":
					voices := []string{"alloy", "echo", "fable", "onyx", "nova", "shimmer"}
					cur := voices[0]
					for _, v := range voices {
						if d.TTSVoice == v {
							cur = v
						}
					}
					if ui.Select(c, &cur, voices).MaxWidth(220).Changed() {
						d.TTSVoice = cur
					}
				default:
					ui.TextInput(c, &d.TTSVoice).Placeholder("mimo_default / alloy").MaxWidth(420)
				}
			})
			ui.Field(c, tr("Style Prompt"), func() {
				ui.TextInput(c, &d.TTSStylePrompt).Placeholder(tr("Optional tone/style instruction for Xiaomi MiMo TTS")).MaxWidth(420)
			})
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			primaryButton(c, tr("Save TTS settings"), false).OnClick(func() { a.saveAIDraft() })
			if a.ttsTesting {
				ui.Spinner(c)
			}
			label := tr("Test TTS")
			if a.ttsTesting {
				label = tr("Testing…")
			}
			quietButtonDisabled(c, label, a.ttsTesting).FontSize(12).OnClick(func() {
				snapshot := *d
				a.ttsTesting = true
				a.ttsTestMsg = ""
				a.ttsTestErr = false
				go func() {
					res, err := a.client.testTTS(&snapshot)
					a.win.Update(func() {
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
			})
			if a.ttsTestMsg != "" {
				if a.ttsTestErr {
					dangerChip(c, a.ttsTestMsg)
				} else {
					accentChip(c, a.ttsTestMsg)
				}
			}
		})
	})
}

// r2PublishSection configures Cloudflare R2 storage and Podcast RSS publishing.
func (a *App) r2PublishSection(c *ui.Context, d *AISettings) {
	a.settingsSection(c, tr("Cloudflare R2 & Podcast Publishing"), tr("Uploads daily digests (JSON + Markdown), podcast MP3 audio, site index (index.json), and Apple Podcasts RSS (podcast.xml) to Cloudflare R2."), func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			enabled := d.R2Enabled
			if ui.Switch(c, &enabled).Changed() {
				d.R2Enabled = enabled
				a.saveAIDraft()
			}
			ui.Text(c, tr("Auto-publish digest & podcast to Cloudflare R2")).FontSize(12.5)
		})
		ui.Form(c, func() {
			ui.Field(c, "R2 Account ID", func() { ui.TextInput(c, &d.R2AccountID).Font("monospace").MaxWidth(420) })
			ui.Field(c, "R2 Bucket", func() { ui.TextInput(c, &d.R2BucketName).Font("monospace").Placeholder("grabby").MaxWidth(420) })
			ui.Field(c, "Access Key ID", func() { ui.TextInput(c, &d.R2AccessKeyID).Font("monospace").MaxWidth(420) })
			ui.Field(c, "Secret Access Key", func() { ui.TextInput(c, &d.R2SecretAccessKey).Password().MaxWidth(420) })
			ui.Field(c, tr("R2 Public URL"), func() {
				ui.TextInput(c, &d.R2PublicBaseURL).Font("monospace").Placeholder("https://assets.yourdomain.com").MaxWidth(420)
			})
			ui.Field(c, tr("Podcast Site URL"), func() {
				ui.TextInput(c, &d.PodcastSiteURL).Font("monospace").Placeholder("https://daily.yourdomain.com").MaxWidth(420)
			})
			ui.Field(c, tr("Podcast Title"), func() { ui.TextInput(c, &d.PodcastTitle).Placeholder("Grabby News 每日播客").MaxWidth(420) })
			ui.Field(c, tr("Podcast Author"), func() { ui.TextInput(c, &d.PodcastAuthor).Placeholder("Grabby AI").MaxWidth(420) })
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			primaryButton(c, tr("Save R2 settings"), false).OnClick(func() { a.saveAIDraft() })
			if a.r2Testing {
				ui.Spinner(c)
			}
			label := tr("Test R2 connection")
			if a.r2Testing {
				label = tr("Testing…")
			}
			quietButtonDisabled(c, label, a.r2Testing).FontSize(12).OnClick(func() {
				snapshot := *d
				a.r2Testing = true
				a.r2TestMsg = ""
				a.r2TestErr = false
				go func() {
					err := a.client.testR2(&snapshot)
					a.win.Update(func() {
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
			})
			if a.r2TestMsg != "" {
				if a.r2TestErr {
					dangerChip(c, a.r2TestMsg)
				} else {
					accentChip(c, a.r2TestMsg)
				}
			}
		})
	})
}

func (a *App) settingsSection(c *ui.Context, title, desc string, fn func()) {
	t := c.Theme()
	ui.Column(c).Children(func() {
		cardSurface(c, 14).Children(func() {
			ui.Column(c).Padding(18, 20, 14, 20).Gap(3).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
				ui.Text(c, title).FontSize(15.5).FontWeight(650).LetterSpacing(-0.2)
				if desc != "" {
					ui.Text(c, desc).FontSize(11.5).TextColor(textSoft(c)).LineHeight(1.55).MaxWidth(720)
				}
			})
			ui.Column(c).Padding(18, 20, 20, 20).Gap(14).Children(fn)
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
	a.win.Update(func() { a.dataBusy = true })
	defer a.win.Update(func() { a.dataBusy = false })

	if err := a.client.exportAllTo(path); err != nil {
		a.win.Update(func() { a.notifyErr(tr("Export failed: %s", err.Error())) })
		return
	}
	a.win.Update(func() { a.notify(tr("Exported to %s", path)) })
}

// wipeAllData clears collected content after an explicit confirmation,
// keeping sources and the AI configuration so the app stays usable.
func (a *App) wipeAllData() {
	if a.dataBusy {
		return
	}
	a.ask(tr("Delete all content"), tr("This deletes every captured item, capture log, AI analysis and digest. Sources and AI settings are kept. It cannot be undone — export your data first if you want a copy."), tr("Delete"), func() error {
		a.win.Update(func() { a.dataBusy = true })
		defer a.win.Update(func() { a.dataBusy = false })
		if err := a.client.wipeData(); err != nil {
			return err
		}
		a.win.Update(func() {
			a.items = nil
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
		a.win.Update(func() {
			a.aiDraft = nil
			a.reloadView("settings")
			a.reloadView("ai")
			a.reloadView("sources")
		})
		_ = out
		return nil
	})
}
