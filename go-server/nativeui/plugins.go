package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
		a.win.Update(func() {
			a.plugins = resp.Plugins
			a.pluginsDir = resp.PluginsDir
			a.pluginSampleCode = resp.SampleTemplate
		})
	}()
}

func (a *App) refreshPluginsAndProviders() {
	resp, err := a.client.reloadPlugins()
	if err != nil {
		a.win.Update(func() { a.notifyErr(err.Error()) })
		return
	}
	provs, _ := a.client.sourceProviders()
	a.win.Update(func() {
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
	a.win.Update(func() {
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

func (a *App) pluginsSettingsTab(c *ui.Context) {
	a.ensurePluginsLoaded()
	t := c.Theme()

	a.settingsSection(c, tr("Data Source Plugins"), tr("Select a .js plugin file to install, drop files into the plugins folder, or write one directly. Enabled plugins automatically appear in the RSS Feeds type list."), func() {
		if a.pluginsDir != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("Plugins folder")).FontSize(12).TextColor(textSoft(c))
				ui.Text(c, a.pluginsDir).FontSize(11.5).Font("monospace").TextColor(textFaint(c)).Grow(1).MaxLines(1)
				if quietButton(c, tr("Open folder")).FontSize(11).Clicked() {
					_ = openExternal(a.pluginsDir)
				}
			})
		}

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if primaryButton(c, tr("Install from file"), false).Clicked() {
				go a.pickInstallPluginFiles()
			}
			if quietButton(c, tr("New JS plugin")).Clicked() {
				a.pluginDraftFile = "my_source.js"
				a.pluginDraftCode = a.pluginSampleCode
				a.pluginEditorOpen = true
			}
			if quietButton(c, tr("Rescan folder")).Clicked() {
				a.runAsync(tr("Plugins reloaded"), func() error {
					a.refreshPluginsAndProviders()
					return nil
				})
			}
			if len(a.plugins) == 0 && a.pluginSampleCode != "" {
				if quietButton(c, tr("Install sample plugin")).Clicked() {
					code := a.pluginSampleCode
					a.runAsync(tr("Sample plugin installed"), func() error {
						if _, err := a.client.installPlugin("v2ex_hot.js", code, true); err != nil {
							return err
						}
						a.refreshPluginsAndProviders()
						return nil
					})
				}
			}
		})

		if len(a.plugins) == 0 {
			hint(c, tr("No JS plugins installed yet. Click “New JS plugin” or “Install sample plugin” to try it out."))
		} else {
			flatPanel(c, func() {
				for i, p := range a.plugins {
					pl := p
					if i > 0 {
						ui.Divider(c)
					}
					ui.Column(c).Padding(12, 16).Gap(6).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, orDefault(pl.Manifest.Name, pl.FileName)).FontSize(13.5).FontWeight(650).Grow(1).MaxLines(1)
							softChip(c, pl.Type)
							if pl.Manifest.Version != "" {
								softChip(c, "v"+pl.Manifest.Version)
							}
							if pl.LoadError == "" {
								on := pl.Enabled
								if ui.Switch(c, &on).Changed() {
									target := on
									a.runAsync(tr("Plugin updated"), func() error {
										if _, err := a.client.togglePlugin(pl.Type, target); err != nil {
											return err
										}
										a.refreshPluginsAndProviders()
										return nil
									})
								}
							}
						})
						if pl.Manifest.Description != "" {
							ui.Text(c, pl.Manifest.Description).FontSize(12).TextColor(textSoft(c)).MaxLines(2)
						}
						if pl.LoadError != "" {
							ui.Text(c, pl.LoadError).FontSize(11.5).TextColor(t.Danger).MaxLines(2)
						}
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							for _, perm := range pl.Manifest.Permissions {
								accentChip(c, perm)
							}
							ui.Spacer(c).Grow(1)
							if pl.LoadError == "" {
								if quietButton(c, tr("Test run")).FontSize(11).Clicked() {
									a.pluginDryRunTarget = pl.Type
									a.pluginDryRunResult = nil
									a.runAsync(tr("Dry run finished"), func() error {
										res, err := a.client.dryRunPlugin(pl.Type, "{}", "")
										if err != nil {
											return err
										}
										a.win.Update(func() {
											a.pluginDryRunResult = &res
										})
										return nil
									})
								}
							}
							if quietButton(c, tr("Delete")).FontSize(11).TextColor(t.Danger).Clicked() {
								a.runAsync(tr("Plugin deleted"), func() error {
									if err := a.client.deletePlugin(pl.Type); err != nil {
										return err
									}
									a.refreshPluginsAndProviders()
									return nil
								})
							}
						})
					})
				}
			})
		}

		if a.pluginDryRunResult != nil {
			res := a.pluginDryRunResult
			cardSurface(c, 12).Children(func() {
				ui.Column(c).Padding(14, 16).Gap(8).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf(tr("Test result · %s (%d ms)"), a.pluginDryRunTarget, res.DurationMs)).FontSize(13).FontWeight(650).Grow(1)
						if quietButton(c, tr("Close")).FontSize(11).Clicked() {
							a.pluginDryRunResult = nil
						}
					})
					if res.Error != "" {
						ui.Text(c, res.Error).FontSize(12).TextColor(t.Danger)
					} else {
						ui.Text(c, fmt.Sprintf(tr("Returned %d items"), len(res.Items))).FontSize(12).TextColor(textSoft(c))
						for i, it := range res.Items {
							if i >= 3 {
								break
							}
							ui.Text(c, fmt.Sprintf("%d. %s — %s", i+1, it.Title, it.URL)).FontSize(11.5).MaxLines(1)
						}
					}
					if len(res.Logs) > 0 {
						ui.Text(c, strings.Join(res.Logs, "\n")).FontSize(11).Font("monospace").TextColor(textFaint(c))
					}
				})
			})
		}
	})
}

func (a *App) pluginEditorDialog(c *ui.Context) {
	if !a.pluginEditorOpen {
		return
	}
	ui.Modal(c, &a.pluginEditorOpen, func() {
		ui.Column(c).MinWidth(580).MaxWidth(680).Padding(6).Gap(12).Children(func() {
			ui.Text(c, tr("Install JS Plugin")).FontSize(18).FontWeight(700)
			hint(c, tr("Export manifest and fetch(ctx). Once saved, the new source type is immediately available under RSS Feeds."))
			ui.Field(c, tr("File name"), func() {
				ui.TextInput(c, &a.pluginDraftFile).Placeholder("my_source.js").Font("monospace").MaxWidth(260)
			})
			ui.Field(c, tr("JavaScript code"), func() {
				ui.TextArea(c, &a.pluginDraftCode).Height(320).Font("monospace").MaxWidth(640)
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if quietButton(c, tr("Cancel")).Clicked() {
					a.pluginEditorOpen = false
				}
				if primaryButton(c, tr("Install & Enable"), false).Clicked() {
					file := strings.TrimSpace(a.pluginDraftFile)
					code := a.pluginDraftCode
					if strings.TrimSpace(code) == "" {
						a.notifyErr(tr("Plugin code is required"))
						return
					}
					a.pluginEditorOpen = false
					a.runAsync(tr("Plugin installed"), func() error {
						if _, err := a.client.installPlugin(file, code, true); err != nil {
							return err
						}
						a.refreshPluginsAndProviders()
						return nil
					})
				}
			})
		})
	})
}
