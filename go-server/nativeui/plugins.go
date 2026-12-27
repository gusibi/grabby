package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (a *App) ensurePluginsLoaded() {
	if a.pluginsLoaded {
		return
	}
	a.pluginsLoaded = true
	go func() {
		resp, err := a.client.listPlugins()
		if err != nil {
			return
		}
		a.post(func() {
			a.plugins = resp.Plugins
			a.pluginsDir = resp.PluginsDir
			a.pluginSampleCode = resp.SampleTemplate
		})
	}()
}

func (a *App) refreshPluginsAndProviders() {
	resp, err := a.client.reloadPlugins()
	if err != nil {
		a.post(func() { a.notifyErr(err.Error()) })
		return
	}
	provs, _ := a.client.sourceProviders()
	a.post(func() {
		a.plugins = resp.Plugins
		a.pluginsDir = resp.PluginsDir
		if provs != nil {
			a.providers = provs
		}
	})
}

func (a *App) pickInstallPluginFiles() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  a.win,
		Title:   tr("Install JS Plugin"),
		Filters: []mygo.FileFilter{{Name: "JavaScript Plugin", Extensions: []string{"js"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	installed := 0
	var lastErr error
	for _, p := range paths {
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if _, instErr := a.client.installPlugin(filepath.Base(p), string(raw), true); instErr != nil {
			lastErr = instErr
			continue
		}
		installed++
	}
	a.refreshPluginsAndProviders()
	a.post(func() {
		if lastErr != nil && installed == 0 {
			a.notifyErr(lastErr.Error())
			return
		}
		if lastErr != nil {
			a.toasts = append(a.toasts, toastMsg{
				Text:  fmt.Sprintf(tr("Installed %d plugins (some failed: %s)"), installed, lastErr.Error()),
				Error: true,
			})
			return
		}
		a.toasts = append(a.toasts, toastMsg{
			Text: fmt.Sprintf(trn(installed, "Installed %d plugin", "Installed %d plugins"), installed),
		})
	})
}

func (a *App) pluginsSettingsTab() {
	a.ensurePluginsLoaded()

	a.settingsSection(tr("Data Source Plugins"), tr("Select a .js plugin file to install, drop files into the plugins folder, or write one directly. Enabled plugins automatically appear in the RSS Feeds type list."), func() {
		if a.pluginsDir != "" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(tr("Plugins folder")).Style(s.FontSize(12), s.TextColor(textSoft()))
				ui.Text(a.pluginsDir).Style(s.FontSize(11.5), s.Font("monospace"), s.TextColor(textFaint()), s.Grow(1), s.MaxLines(1))
				quietButton(tr("Open folder")).Style(s.FontSize(11)).OnClick(a.action(func() {
					_ = openPath(a.pluginsDir)
				}))
			})
		}

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			primaryButton(tr("Install from file"), false).OnClick(a.action(func() {
				go a.pickInstallPluginFiles()
			}))
			quietButton(tr("New JS plugin")).OnClick(a.action(func() {
				a.pluginDraftFile = "my_source.js"
				a.pluginDraftCode = a.pluginSampleCode
				a.pluginEditorOpen = true
			}))
			quietButton(tr("Rescan folder")).OnClick(a.action(func() {
				a.runAsync(tr("Plugins reloaded"), func() error {
					a.refreshPluginsAndProviders()
					return nil
				})
			}))
			if len(a.plugins) == 0 && a.pluginSampleCode != "" {
				quietButton(tr("Install sample plugin")).OnClick(a.action(func() {
					code := a.pluginSampleCode
					a.runAsync(tr("Sample plugin installed"), func() error {
						if _, err := a.client.installPlugin("v2ex_hot.js", code, true); err != nil {
							return err
						}
						a.refreshPluginsAndProviders()
						return nil
					})
				}))
			}
		})

		if len(a.plugins) == 0 {
			hint(tr("No JS plugins installed yet. Click “New JS plugin” or “Install sample plugin” to try it out."))
		} else {
			flatPanel(func() {
				for i, p := range a.plugins {
					pl := p
					if i > 0 {
						ui.Divider()
					}
					ui.Column().Style(s.Padding(12, 16), s.Gap(6)).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(orDefault(pl.Manifest.Name, pl.FileName)).Style(s.FontSize(13.5), s.FontWeight(650), s.Grow(1), s.MaxLines(1))
							softChip(pl.Type)
							if pl.Manifest.Version != "" {
								softChip("v" + pl.Manifest.Version)
							}
							if pl.LoadError == "" {
								on := pl.Enabled
								switchInput(&on).OnChange(a.action(func() {
									target := on
									a.runAsync(tr("Plugin updated"), func() error {
										if _, err := a.client.togglePlugin(pl.Type, target); err != nil {
											return err
										}
										a.refreshPluginsAndProviders()
										return nil
									})
								}))
							}
						})
						if pl.Manifest.Description != "" {
							ui.Text(pl.Manifest.Description).Style(s.FontSize(12), s.TextColor(textSoft()), s.MaxLines(2))
						}
						if pl.LoadError != "" {
							ui.Text(pl.LoadError).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger), s.MaxLines(2))
						}
						a.pluginSharedSecretsRow(pl)
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							for _, perm := range pl.Manifest.Permissions {
								accentChip(perm)
							}
							ui.Spacer().Style(s.Grow(1))
							if pl.LoadError == "" {
								quietButton(tr("Test run")).Style(s.FontSize(11)).OnClick(a.action(func() {
									a.pluginDryRunTarget = pl.Type
									a.pluginDryRunResult = nil
									a.runAsync(tr("Dry run finished"), func() error {
										res, err := a.client.dryRunPlugin(pl.Type, "{}", "")
										if err != nil {
											return err
										}
										a.post(func() {
											a.pluginDryRunResult = &res
										})
										return nil
									})
								}))
							}
							quietButton(tr("Delete")).Style(s.FontSize(11), s.TextColor(s.Palette.Danger)).OnClick(a.action(func() {
								name := orDefault(pl.Manifest.Name, pl.Type)
								a.ask(tr("Delete plugin"), tr("“%s” and its files will be removed. This cannot be undone.", name), tr("Delete"), func() error {
									if err := a.client.deletePlugin(pl.Type); err != nil {
										return err
									}
									a.refreshPluginsAndProviders()
									return nil
								})
							}))
						})
					})
				}
			})
		}

		if a.pluginDryRunResult != nil {
			res := a.pluginDryRunResult
			cardSurface(12).Children(func() {
				ui.Column().Style(s.Padding(14, 16), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Textf(tr("Test result · %s (%d ms)"), a.pluginDryRunTarget, res.DurationMs).Style(s.FontSize(13), s.FontWeight(650), s.Grow(1))
						quietButton(tr("Close")).Style(s.FontSize(11)).OnClick(a.action(func() {
							a.pluginDryRunResult = nil
						}))
					})
					if res.Error != "" {
						ui.Text(res.Error).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					} else {
						ui.Textf(tr("Returned %d items"), len(res.Items)).Style(s.FontSize(12), s.TextColor(textSoft()))
						for i, it := range res.Items {
							if i >= 3 {
								break
							}
							ui.Textf("%d. %s — %s", i+1, it.Title, it.URL).Style(s.FontSize(11.5), s.MaxLines(1))
						}
					}
					if len(res.Logs) > 0 {
						ui.Text(strings.Join(res.Logs, "\n")).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(textFaint()))
					}
				})
			})
		}
	})
}

func (a *App) pluginEditorDialog() {
	a.modal(&a.pluginEditorOpen, func() {
		ui.Column().Style(s.MinWidth(580), s.MaxWidth(680), s.Padding(6), s.Gap(12)).Children(func() {
			ui.Text(tr("Install JS Plugin")).Style(s.FontSize(18), s.FontWeight(700))
			hint(tr("Export manifest and fetch(ctx). Once saved, the new source type is immediately available under RSS Feeds."))
			ui.Field(tr("File name"), func() {
				textInput(&a.pluginDraftFile).Placeholder("my_source.js").Style(s.Font("monospace"), s.MaxWidth(260))
			})
			ui.Field(tr("JavaScript code"), func() {
				if a.pluginCodeEditor == nil {
					buf := editor.NewBuffer(a.pluginDraftCode)
					buf.SetLanguage(editor.LanguageFor("plugin.js"))
					a.pluginCodeEditor = &editor.State{
						Buffer:            buf,
						SoftWrap:          true,
						NoScrollbarCarets: true,
						Label:             tr("JavaScript code"),
					}
				}
				ui.Box().Style(s.Height(340), s.Width(s.Fill), s.MaxWidth(640), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip)).Children(func() {
					editor.View(a.pluginCodeEditor).Style(s.Width(s.Fill), s.Height(s.Fill))
				})
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				quietButton(tr("Cancel")).OnClick(a.action(func() {
					a.pluginEditorOpen = false
					a.pluginCodeEditor = nil
				}))
				primaryButton(tr("Install & Enable"), false).OnClick(a.action(func() {
					file := strings.TrimSpace(a.pluginDraftFile)
					code := a.pluginDraftCode
					if a.pluginCodeEditor != nil && a.pluginCodeEditor.Buffer != nil {
						code = a.pluginCodeEditor.Buffer.String()
						a.pluginDraftCode = code
					}
					if strings.TrimSpace(code) == "" {
						a.notifyErr(tr("Plugin code is required"))
						return
					}
					a.pluginEditorOpen = false
					a.pluginCodeEditor = nil
					a.runAsync(tr("Plugin installed"), func() error {
						if _, err := a.client.installPlugin(file, code, true); err != nil {
							return err
						}
						a.refreshPluginsAndProviders()
						return nil
					})
				}))
			})
		})
	})
}

func isSensitivePluginKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return k == "api_key" || k == "apikey" || k == "token" || k == "password" ||
		strings.HasSuffix(k, "_key") || strings.HasSuffix(k, "_token") || strings.HasSuffix(k, "_secret")
}

func (a *App) pluginSharedSecretsRow(pl PluginInfo) {
	if pl.LoadError != "" {
		return
	}
	var fields []ProviderFieldSpec
	for _, f := range pl.Manifest.ConfigSchema {
		if isSensitivePluginKey(f.Key) {
			fields = append(fields, f)
		}
	}
	if len(fields) == 0 {
		return
	}
	if a.pluginSecretDraft == nil {
		a.pluginSecretDraft = map[string]string{}
	}
	for _, f := range fields {
		field := f
		draftKey := pl.Type + ":" + field.Key
		val := a.pluginSecretDraft[draftKey]
		st := pl.Secrets[field.Key]
		placeholder := tr("Enter shared %s", field.Key)
		if st.Set {
			placeholder = tr("Configured (%s) · enter new value to replace", st.Masked)
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			if st.Set {
				accentChip(tr("Shared key set"))
			} else {
				softChip(tr("Shared key unset"))
			}
			textInput(&val).Password(true).Placeholder(placeholder).Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(340)).OnChange(a.action(func() {
				a.pluginSecretDraft[draftKey] = val
			}))
			quietButton(tr("Save key")).Style(s.FontSize(11)).OnClick(a.action(func() {
				v := strings.TrimSpace(a.pluginSecretDraft[draftKey])
				if v == "" {
					a.notifyErr(tr("Enter a key first."))
					return
				}
				a.runAsync(tr("Shared plugin key saved"), func() error {
					updated, err := a.client.savePluginSecrets(pl.Type, map[string]string{field.Key: v})
					if err != nil {
						return err
					}
					a.post(func() {
						delete(a.pluginSecretDraft, draftKey)
						for i := range a.plugins {
							if a.plugins[i].Type == pl.Type {
								a.plugins[i].Secrets = updated
							}
						}
					})
					return nil
				})
			}))
			if st.Set {
				quietButton(tr("Clear")).Style(s.FontSize(11)).OnClick(a.action(func() {
					a.runAsync(tr("Shared plugin key cleared"), func() error {
						updated, err := a.client.savePluginSecrets(pl.Type, map[string]string{field.Key: ""})
						if err != nil {
							return err
						}
						a.post(func() {
							for i := range a.plugins {
								if a.plugins[i].Type == pl.Type {
									a.plugins[i].Secrets = updated
								}
							}
						})
						return nil
					})
				}))
			}
		})
	}
}
