package nativeui

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) initAIDraft() {
	base := AISettings{QualityThreshold: 7, Strategy: "single", ASRMode: "auto", ASRProvider: "groq", ASRBaseURL: "https://api.groq.com/openai/v1", ASRModel: "whisper-large-v3-turbo"}
	if a.aiSettings != nil {
		base = *a.aiSettings
		base.Profiles = append([]ProviderProfile(nil), a.aiSettings.Profiles...)
	}
	for i := range base.Profiles {
		if len(base.Profiles[i].Models) == 0 && base.Profiles[i].Model != "" {
			base.Profiles[i].Models = []string{base.Profiles[i].Model}
		}
		normalizeProfileModels(&base.Profiles[i])
	}
	a.aiDraft = &base
	a.promptSystem = base.SystemPrompt
	a.promptDaily = base.DailyPrompt
	a.promptPodcast = base.PodcastScriptPrompt
	if a.aiProfileIndex >= len(base.Profiles) {
		a.aiProfileIndex = 0
	}
}

func (a *App) ensureAIDraft() *AISettings {
	if a.aiDraft == nil {
		a.initAIDraft()
	}
	return a.aiDraft
}

func (a *App) currentProfile() *ProviderProfile {
	d := a.aiDraft
	if d == nil || len(d.Profiles) == 0 {
		return nil
	}
	if a.aiProfileIndex < 0 || a.aiProfileIndex >= len(d.Profiles) {
		a.aiProfileIndex = 0
	}
	return &d.Profiles[a.aiProfileIndex]
}

// modelKey identifies a model regardless of the driver namespace the server
// stores ("custom/deepseek-chat" and "deepseek-chat" are the same choice).
func modelKey(model string) string {
	return strings.ToLower(displayModel(strings.TrimSpace(model)))
}

// hasProfileModel reports whether models already holds model, ignoring the
// driver namespace.
func hasProfileModel(models []string, model string) bool {
	key := modelKey(model)
	for _, m := range models {
		if modelKey(m) == key {
			return true
		}
	}
	return false
}

// normalizeProfileModels trims and de-dupes a profile's model list, and keeps
// the preferred model pointing at one of the selected models.
func normalizeProfileModels(p *ProviderProfile) {
	if p == nil {
		return
	}
	models := make([]string, 0, len(p.Models))
	seen := make(map[string]bool, len(p.Models))
	for _, raw := range p.Models {
		m := strings.TrimSpace(raw)
		if m == "" {
			continue
		}
		key := modelKey(m)
		if seen[key] {
			continue
		}
		seen[key] = true
		models = append(models, m)
	}
	p.Models = models
	if len(models) == 0 {
		p.Model = ""
		return
	}
	if !hasProfileModel(models, p.Model) {
		p.Model = models[0]
	}
}

// toggleProfileModel adds or removes one model from a profile. The first
// selection becomes the preferred model; removing it falls back to the next.
func (a *App) toggleProfileModel(p *ProviderProfile, model string, on bool) {
	if p == nil {
		return
	}
	if on {
		if !hasProfileModel(p.Models, model) {
			p.Models = append(p.Models, strings.TrimSpace(model))
		}
	} else {
		kept := make([]string, 0, len(p.Models))
		key := modelKey(model)
		for _, m := range p.Models {
			if modelKey(m) != key {
				kept = append(kept, m)
			}
		}
		p.Models = kept
	}
	normalizeProfileModels(p)
}

func profileTitle(p ProviderProfile, i int) string {
	name := p.Name
	if name == "" {
		name = tr("Profile %d", i+1)
	}
	if p.Provider != "" {
		return fmt.Sprintf("%s · %s", name, p.Provider)
	}
	return name
}

// readerModelsBody configures the dedicated models used by the reader's
// translate and AI-brief actions. Both may follow the analysis route.
func (a *App) readerModelsBody() {
	d := a.ensureAIDraft()
	ui.Column().Style(style.Gap(14)).Children(func() {
		ui.Form(func() {
			ui.Field(tr("Translation language"), func() {
				textInput(&d.TranslationTargetLanguage).Placeholder(tr("Simplified Chinese")).Style(style.MaxWidth(240))
			})
			a.readerModelField(tr("Translation model"), d, &d.TranslationProfileID, &d.TranslationModel)
			a.readerModelField(tr("Explanation model"), d, &d.InterpretationProfileID, &d.InterpretationModel)
		})
		hint(tr("Leave these empty to follow the active profile and its preferred model. These models only power translation and AI explanations in the reader; automatic analysis is unaffected."))
	})
}

func (a *App) readerModelField(label string, d *AISettings, profileID, model *string) {
	ui.Field(label, func() {
		ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
			labels := []string{tr("Follow the default profile")}
			ids := []string{""}
			for i, p := range d.Profiles {
				labels = append(labels, profileTitle(p, i))
				ids = append(ids, p.ID)
			}
			cur := labels[0]
			profile := a.profileByID(d, *profileID)
			if profile != nil {
				for i, p := range d.Profiles {
					if p.ID == profile.ID {
						cur = labels[i+1]
						break
					}
				}
			} else {
				*profileID = ""
				*model = ""
			}
			selectInput(&cur, labels).Style(style.Width(240)).OnChange(a.action(func() {
				for i, l := range labels {
					if l == cur {
						*profileID = ids[i]
						*model = ""
						break
					}
				}
				profile = a.profileByID(d, *profileID)
			}))
			if profile == nil {
				return
			}
			models := profile.EffectiveModels()
			if len(models) == 0 {
				hint(tr("This profile has no models yet."))
				return
			}
			modelLabels := []string{tr("Profile preferred model")}
			modelIDs := []string{""}
			for _, m := range models {
				modelLabels = append(modelLabels, displayModel(m))
				modelIDs = append(modelIDs, m)
			}
			curModel := tr("Profile preferred model")
			matchedModel := false
			for i, m := range models {
				if m == *model || (*model != "" && displayModel(m) == displayModel(*model)) {
					curModel = modelLabels[i+1]
					*model = m
					matchedModel = true
					break
				}
			}
			if !matchedModel {
				*model = ""
			}
			selectInput(&curModel, modelLabels).Style(style.Width(210)).OnChange(a.action(func() {
				for i, l := range modelLabels {
					if l == curModel {
						*model = modelIDs[i]
						break
					}
				}
			}))
		})
	})
}

func (a *App) profileByID(d *AISettings, id string) *ProviderProfile {
	if d == nil || id == "" {
		return nil
	}
	for i := range d.Profiles {
		if d.Profiles[i].ID == id {
			return &d.Profiles[i]
		}
	}
	return nil
}

// displayModel trims a driver namespace for the picker label.
func displayModel(model string) string {
	for _, prefix := range []string{"openai/", "anthropic/", "googleai/", "vertexai/", "ollama/", "custom/"} {
		if strings.HasPrefix(model, prefix) {
			return strings.TrimPrefix(model, prefix)
		}
	}
	return model
}

// normalizeEndpoint makes base URLs comparable across the settings draft and
// the catalog snapshot.
func normalizeEndpoint(s string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(s)), "/")
}

// discoverKey scopes a provider-reported model list to the endpoint that
// returned it, so changing the base URL does not keep stale options.
func discoverKey(provider, baseURL string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + "|" + normalizeEndpoint(baseURL)
}

// catalogProviderFor finds the catalog provider a draft profile points at.
// Custom endpoints (relay services and local gateways) are matched by base
// URL; the recognized providers are matched by their catalog id.
func (a *App) catalogProviderFor(p *ProviderProfile) *CatalogProvider {
	if p == nil || len(a.aiCatalog) == 0 {
		return nil
	}
	if base := normalizeEndpoint(p.BaseURL); base != "" {
		for i := range a.aiCatalog {
			if normalizeEndpoint(a.aiCatalog[i].API) == base {
				return &a.aiCatalog[i]
			}
		}
	}
	provider := strings.ToLower(strings.TrimSpace(p.Provider))
	switch provider {
	case "gemini", "googleai":
		provider = "google"
	case "claude":
		provider = "anthropic"
	case "", "custom", "lmstudio":
		return nil
	}
	for i := range a.aiCatalog {
		if strings.EqualFold(a.aiCatalog[i].ID, provider) {
			return &a.aiCatalog[i]
		}
	}
	return nil
}

// modelCandidates is the union of the profile's own models, the catalog list
// for its endpoint, and whatever the provider returned on the last fetch.
func (a *App) modelCandidates(p *ProviderProfile) []string {
	seen := make(map[string]bool, 32)
	out := make([]string, 0, 32)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		key := modelKey(id)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, id)
	}
	for _, m := range p.Models {
		add(m)
	}
	if cp := a.catalogProviderFor(p); cp != nil {
		for _, m := range cp.Models {
			add(m.ID)
		}
	}
	for _, m := range a.aiDiscovered[discoverKey(p.Provider, p.BaseURL)] {
		add(m)
	}
	return out
}

// modelPicker is the model field: a preferred-model dropdown over the chosen
// models, a checkbox per available model, and a manual ID entry as the escape
// hatch for endpoints neither the catalog nor discovery knows.
func (a *App) modelPicker(p *ProviderProfile) {
	candidates := a.modelCandidates(p)
	meta := map[string]CatalogModel{}
	if cp := a.catalogProviderFor(p); cp != nil {
		for _, m := range cp.Models {
			meta[modelKey(m.ID)] = m
		}
	}

	ui.Column().Style(style.Gap(10)).Children(func() {
		// Preferred model: the one used first by the single-model strategy.
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
			if len(p.Models) > 0 {
				labels := make([]string, len(p.Models))
				idx := 0
				for i, m := range p.Models {
					labels[i] = displayModel(m)
					if modelKey(m) == modelKey(p.Model) {
						idx = i
					}
				}
				cur := labels[idx]
				ui.Text(tr("Preferred model")).Style(style.FontSize(11), style.TextColor(textSoft()))
				selectInput(&cur, labels).Style(style.Width(240)).OnChange(a.action(func() {
					for i, label := range labels {
						if label == cur {
							model := p.Models[i]
							copy(p.Models[1:i+1], p.Models[:i])
							p.Models[0], p.Model = model, model
							break
						}
					}
				}))
			}
			ui.Text(tr("%d selected", len(p.Models))).Style(style.FontSize(11), style.TextColor(textFaint()))
			label := tr("Manage models")
			if a.aiModelPickerOpen {
				label = tr("Hide model list")
			}
			quietButton(label).OnClick(a.action(func() {
				a.aiModelPickerOpen = !a.aiModelPickerOpen
			}))
		})

		if !a.aiModelPickerOpen {
			return
		}
		search, saveSearch := draftSignal(&a.aiModelSearch)
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.TextInput(search).OnChange(saveSearch).Placeholder(tr("Search models")).Style(style.Width(180))
			busy := a.aiDiscoverBusy
			quietButtonDisabled(tr("Fetch from provider"), busy).OnClick(a.action(func() {
				if busy {
					return
				}
				a.discoverModels()
			}))
			quietButtonDisabled(tr("Refresh catalog"), a.aiCatalogBusy).OnClick(a.action(func() {
				if a.aiCatalogBusy {
					return
				}
				a.loadAIModelCatalog(true)
			}))
			if busy || a.aiCatalogBusy {
				ui.Spinner()
			}
		})

		// One status line for both sources; the provider fetch wins because
		// it is the more specific answer for the current endpoint.
		msg, isErr := a.aiDiscoverMsg, a.aiDiscoverErr
		if msg == "" {
			msg, isErr = a.aiCatalogMsg, a.aiCatalogErr
		}
		ui.Row().Children(func() {
			if msg != "" {
				color := style.Palette.TextMuted
				if isErr {
					color = style.Palette.Danger
				}
				ui.Text(msg).Style(style.FontSize(11), style.TextColor(color), style.MaxWidth(560), style.MaxLines(2))
			} else if len(candidates) == 0 {
				hint(tr("No models yet. Choose “Fetch from provider”, or enter a model ID by hand below."))
			} else {
				hint(tr("Check the models to analyze with. The preferred model is used by the single-model strategy."))
			}
		})

		ui.Dynamic(func() {
			if len(candidates) > 0 {
				query := strings.ToLower(strings.TrimSpace(search.Get()))
				matches := make([]string, 0, len(candidates))
				for _, id := range candidates {
					if query != "" && !strings.Contains(strings.ToLower(id), query) &&
						!strings.Contains(strings.ToLower(displayModel(id)), query) {
						continue
					}
					matches = append(matches, id)
				}
				const maxShown = 24
				ui.Column().Style(style.Gap(1), style.MaxWidth(560)).Children(func() {
					for i, id := range matches {
						if i >= maxShown {
							return
						}
						id := id
						checked := hasProfileModel(p.Models, id)
						box := checkboxInput(&checked, displayModel(id))
						if cm, ok := meta[modelKey(id)]; ok && cm.Context > 0 {
							box.Tooltip(fmt.Sprintf(tr("%s · %s context"), cm.ID, humanTokens(cm.Context)))
						}
						box.OnChange(a.action(func() {
							a.toggleProfileModel(p, id, checked)
						}))
					}
				})
				if len(matches) > maxShown {
					hint(tr("%d more models. Narrow the list with the search above.", len(matches)-maxShown))
				} else if len(matches) == 0 {
					hint(tr("No matching models."))
				}
			}

		})

		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			manual := a.aiManualOpen
			checkboxInput(&manual, tr("Enter a model ID manually")).OnChange(a.action(func() {
				a.aiManualOpen = manual
			}))
			if !a.aiManualOpen {
				return
			}
			textInput(&a.aiManualModel).Placeholder(tr("e.g. gpt-4o-mini")).Style(style.Font("monospace"), style.Width(260))
			quietButton(tr("Add model")).OnClick(a.action(func() {
				if id := strings.TrimSpace(a.aiManualModel); id != "" {
					a.toggleProfileModel(p, id, true)
					a.aiManualModel = ""
				}
			}))
		})
	})
}

// ensureAIModelCatalog loads the shared model catalog once per session. It is
// called when the model tab is shown so the first network call never blocks
// the page.
func (a *App) ensureAIModelCatalog() {
	if a.aiCatalogLoaded || a.aiCatalogTried || a.aiCatalogBusy || a.win == nil {
		return
	}
	a.loadAIModelCatalog(false)
}

func (a *App) loadAIModelCatalog(refresh bool) {
	if a.aiCatalogBusy || a.win == nil {
		return
	}
	a.aiCatalogBusy = true
	a.aiCatalogTried = true
	a.aiCatalogErr = false
	a.aiCatalogMsg = tr("Loading the model catalog…")
	go func() {
		providers, err := a.client.modelCatalog(refresh)
		a.post(func() {
			a.aiCatalogBusy = false
			if err != nil {
				a.aiCatalogErr = true
				a.aiCatalogMsg = tr("Model catalog unavailable: %s", err.Error())
				return
			}
			a.aiCatalog = providers
			a.aiCatalogLoaded = true
			total := 0
			for _, p := range providers {
				total += len(p.Models)
			}
			a.aiCatalogMsg = tr("Catalog: %d providers · %d models", len(providers), total)
		})
	}()
}

func (a *App) aiView() ui.Element {
	return ui.ScrollView().TrackScroll(a.scrollState("page:ai")).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Padding(24, 30), style.Gap(16)).Children(func() {
			a.errorBanner()
			a.aiStatsPanel()
			a.aiUsagePanel()
			a.aiCategoriesPanel()

			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(tr("AI picks")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3), style.Grow(1))
				ui.Text(tr("Quality score ≥ 7")).Style(style.FontSize(11.5), style.TextColor(textSoft()))
			})
			a.searchBar("ai")
			a.filter("ai")
			items := a.currentItems()
			if len(items) == 0 {
				emptyState(tr("No AI picks yet"), tr("Once AI analysis is on, items above the quality threshold appear here."))
			} else {
				a.feedGrid(items, a.cardColumns())
				a.loadMoreRow("ai")
			}
		})
	})
}

func (a *App) aiStatsPanel() {
	avg := "—"
	if a.aiStats.AverageScore > 0 {
		avg = fmt.Sprintf("%.1f", a.aiStats.AverageScore)
	}
	statsBar(
		statItem{Value: fmt.Sprint(a.aiStats.TotalProcessed), Label: tr("Analyzed")},
		statItem{Value: fmt.Sprint(a.aiStats.TotalPending), Label: tr("Pending")},
		statItem{Value: fmt.Sprint(a.aiStats.QueueLength), Label: tr("Queued")},
		statItem{Value: avg, Label: tr("Average score")},
	)
}

func (a *App) savedAnalysisRoute() {
	saved := a.aiSettings
	if saved == nil {
		return
	}
	route := tr("No eligible profile")
	switch saved.Strategy {
	case "round-robin":
		route = tr("Round robin")
	case "failover":
		route = tr("Failover")
	default:
		route = tr("Uses available profiles by priority")
		for i, p := range saved.Profiles {
			if p.ID == saved.ActiveProfileID && !p.Disabled && len(p.EffectiveModels()) > 0 {
				route = profileTitle(p, i) + " / " + displayModel(p.EffectiveModels()[0])
				break
			}
		}
	}
	eligible := false
	for _, p := range saved.Profiles {
		if !p.Disabled && len(p.EffectiveModels()) > 0 {
			eligible = true
			break
		}
	}
	if !eligible {
		route = tr("No eligible profile")
	}
	if !saved.Enabled {
		route = tr("Automatic analysis is off")
	}

	ui.Column().Style(style.Padding(12, 14), style.Gap(5), style.Radius(8), style.Background(bgSubtle())).Children(func() {
		ui.Text(tr("Saved analysis routing")).Style(style.FontSize(11), style.TextColor(textSoft()))
		ui.Text(route).Style(style.FontSize(13), style.FontWeight(650), style.MaxLines(3))
		if a.aiUsage == nil {
			hint(tr("Analysis usage is unavailable."))
		} else if call := a.aiUsage.LatestAnalysis; call != nil {
			label := call.ConnectionID
			for i, p := range saved.Profiles {
				if p.ID == call.ConnectionID {
					label = profileTitle(p, i)
					break
				}
			}
			hint(tr("Last successful analysis: %s / %s · %s", label, call.ModelID, call.CreatedAt.Local().Format("2006-01-02 15:04:05")))
		} else {
			hint(tr("No successful analysis call recorded."))
		}
	})
}

// aiSettingsBody is the model and connection editor. It lives on the Settings
// page, not the AI page, which stays a view over the analysis results.
func (a *App) aiSettingsBody() {
	d := a.ensureAIDraft()
	ui.Column().Style(style.Gap(14)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			enabled := d.Enabled
			switchInput(&enabled).OnChange(a.action(func() {
				d.Enabled = enabled
			}))
			ui.Text(tr("Analyze new items automatically")).Style(style.FontSize(12.5))
			ui.Text(map[bool]string{true: tr("On"), false: tr("Off")}[enabled]).Style(style.FontSize(11), style.TextColor(textSoft()))
			ui.Spacer().Style(style.Grow(1))
		})
		a.savedAnalysisRoute()
		ui.Form(func() {
			ui.Field(tr("Strategy"), func() {
				labels := []string{tr("Prefer one profile"), tr("Round robin"), tr("Failover")}
				ids := []string{"single", "round-robin", "failover"}
				index := 0
				for i, id := range ids {
					if d.Strategy == id {
						index = i
						break
					}
				}
				label := labels[index]
				selectInput(&label, labels).Style(style.Width(220)).OnChange(a.action(func() {
					for i, choice := range labels {
						if label == choice {
							d.Strategy = ids[i]
							break
						}
					}
				}))
			})
		})
		switch d.Strategy {
		case "round-robin":
			hint(tr("Cycles through enabled models in priority order."))
		case "failover":
			hint(tr("Uses the first available model in priority order. Lower numbers come first."))
		default:
			hint(tr("Tries the preferred profile first, then falls back to other enabled profiles."))
		}

		if len(d.Profiles) == 0 {
			ui.Row().Style(style.Gap(8)).Children(func() {
				quietButton(tr("Add profile")).OnClick(a.action(func() { a.addProfile() }))
				quietButton(tr("Import existing config")).OnClick(a.action(func() { a.importAIConfig() }))
			})
			return
		}

		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(tr("Provider profiles")).Style(style.FontSize(13), style.FontWeight(650))
			quietButton(tr("Add")).OnClick(a.action(func() { a.addProfile() }))
			quietButton(tr("Import")).OnClick(a.action(func() { a.importAIConfig() }))
		})
		ui.Column().Style(style.Gap(4)).Children(func() {
			for i, profile := range d.Profiles {
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					button := softChip
					if i == a.aiProfileIndex {
						button = accentChip
					}
					button(profileTitle(profile, i)).OnClick(a.action(func() {
						a.aiProfileIndex = i
						a.resetModelPicker()
					}))
					if profile.Disabled {
						ui.Text(tr("Disabled")).Style(style.FontSize(11), style.TextColor(textSoft()))
					} else if len(profile.EffectiveModels()) == 0 {
						ui.Text(tr("No model selected")).Style(style.FontSize(11), style.TextColor(textSoft()))
					} else {
						ui.Text(tr("Priority %d · %d models", profile.Priority, len(profile.EffectiveModels()))).Style(style.FontSize(11), style.TextColor(textSoft()))
					}
					if (d.Strategy == "" || d.Strategy == "single") && profile.ID == d.ActiveProfileID {
						ui.Text(tr("Preferred profile")).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
					}
				})
			}
		})
		p := a.currentProfile()
		if p == nil {
			return
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(tr("Editing %s", profileTitle(*p, a.aiProfileIndex))).Style(style.FontSize(13), style.FontWeight(650), style.MaxLines(2))
			if (d.Strategy == "" || d.Strategy == "single") && p.ID != d.ActiveProfileID {
				unavailable := p.Disabled || len(p.EffectiveModels()) == 0
				quietButtonDisabled(tr("Set as preferred"), unavailable).OnClick(a.action(func() {
					if unavailable {
						return
					}
					d.ActiveProfileID = p.ID
				}))
			}
			quietButton(tr("Delete")).OnClick(a.action(func() { a.removeProfile() }))
		})
		ui.Form(func() {
			ui.Field(tr("Name"), func() {
				textInput(&p.Name).Placeholder(profileTitle(*p, a.aiProfileIndex)).Style(style.MaxWidth(420))
			})
			ui.Field("Provider", func() {
				providers := []string{"openai", "anthropic", "gemini", "custom", "ollama", "lmstudio"}
				cur := p.Provider
				selectInput(&cur, providers).Style(style.MaxWidth(240)).OnChange(a.action(func() {
					p.Provider = cur
					a.resetModelPicker()
				}))
			})
			ui.Field("Base URL", func() {
				placeholder := tr("Leave empty to use the official endpoint")
				if cp := a.catalogProviderFor(p); cp != nil && cp.API != "" {
					placeholder = cp.API
				}
				textInput(&p.BaseURL).Placeholder(placeholder).Style(style.Font("monospace"), style.MaxWidth(420))
			})
			ui.Field("API Key", func() {
				textInput(&p.APIKey).Password(true).Placeholder("sk-…").Style(style.MaxWidth(420))
			})
			ui.Field(tr("Model"), func() {
				a.modelPicker(p)
			})
			ui.Field(tr("Requests per minute"), func() {
				rpm := float64(p.RequestsPerMinute)
				numberStepper(&rpm, 0, 120, 1, tr(" req"), func() {
					p.RequestsPerMinute = int(rpm)
				})
			})
			if d.Strategy == "failover" || d.Strategy == "round-robin" {
				ui.Field(tr("Priority"), func() {
					priority := float64(p.Priority)
					numberStepper(&priority, 1, 999, 1, "", func() {
						p.Priority = int(priority)
					})
				})
			}
			ui.Field(tr("Disabled"), func() {
				disabled := p.Disabled
				switchInput(&disabled).OnChange(a.action(func() {
					p.Disabled = disabled
				}))
			})
			ui.Field(tr("Quality threshold"), func() {
				threshold := float64(d.QualityThreshold)
				numberStepper(&threshold, 1, 10, 1, tr(" pts"), func() {
					d.QualityThreshold = int(threshold)
				})
			})

		})

		// The page has one primary save at the bottom; this section only offers
		// the connection test so there is a single commit point for the form.
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			busy := a.aiBusy
			test := quietButton(tr("Test connection")).Disabled(busy)
			test.OnClick(a.action(func() {
				if busy {
					return
				}
				a.testAIDraft()
			}))
			if a.aiTestMsg != "" {
				color := style.Palette.Success
				if a.aiTestErr {
					color = style.Palette.Danger
				}
				ui.Text(a.aiTestMsg).Style(style.FontSize(11), style.TextColor(color), style.Grow(1), style.MaxLines(2))
			} else {
				hint(tr("Sends one request with the current settings to check the key and model."))
			}
		})
	})
}

func (a *App) addProfile() {
	d := a.ensureAIDraft()
	p := ProviderProfile{
		ID:                uuid.NewString(),
		Priority:          len(d.Profiles) + 1,
		Provider:          "openai",
		RequestsPerMinute: 10,
	}
	d.Profiles = append(d.Profiles, p)
	a.aiProfileIndex = len(d.Profiles) - 1
	if d.ActiveProfileID == "" {
		d.ActiveProfileID = p.ID
	}
	a.resetModelPicker()
}

func (a *App) resetModelPicker() {
	a.aiModelSearch = ""
	a.aiModelPickerOpen = false
	a.aiManualOpen = false
	a.aiManualModel = ""
	a.aiDiscoverMsg = ""
	a.aiTestMsg = ""
}

func (a *App) removeProfile() {
	d := a.ensureAIDraft()
	if len(d.Profiles) == 0 {
		return
	}
	idx := a.aiProfileIndex
	removed := d.Profiles[idx]
	a.ask(tr("Delete profile"), tr("“%s” will be deleted.", profileTitle(removed, idx)), tr("Delete"), func() error {
		a.post(func() {
			d.Profiles = append(d.Profiles[:idx], d.Profiles[idx+1:]...)
			if a.aiProfileIndex >= len(d.Profiles) {
				a.aiProfileIndex = max(0, len(d.Profiles)-1)
			}
			if d.ActiveProfileID == removed.ID {
				d.ActiveProfileID = ""
				if len(d.Profiles) > 0 {
					d.ActiveProfileID = d.Profiles[0].ID
				}
			}
			a.resetModelPicker()
		})
		return nil
	})
}

func (a *App) saveAIDraft() {
	d := a.ensureAIDraft()
	// Enabling AI means content will leave the machine, so the first save
	// asks for the same consent the onboarding guide does.
	if d.Enabled && !a.aiConsent {
		a.consentAsk = true
		return
	}
	a.persistAIDraft(d)
}

func (a *App) persistAIDraft(d *AISettings) {
	for i := range d.Profiles {
		normalizeProfileModels(&d.Profiles[i])
	}
	d.SystemPrompt = a.promptSystem
	d.DailyPrompt = a.promptDaily
	d.PodcastScriptPrompt = a.promptPodcast
	if d.ActiveProfileID == "" && len(d.Profiles) > 0 {
		d.ActiveProfileID = d.Profiles[0].ID
	}
	cp := *d
	cp.Profiles = append([]ProviderProfile(nil), d.Profiles...)
	a.aiBusy = true
	go func() {
		err := a.client.saveAISettings(cp)
		a.post(func() {
			a.aiBusy = false
			if err != nil {
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				return
			}
			a.aiDraft = nil
			a.aiTestMsg = ""
			a.toasts = append(a.toasts, toastMsg{Text: tr("AI settings saved")})
			a.reloadView("ai")
			a.reloadView("settings")
		})
	}()
}

func (a *App) testAIDraft() {
	a.ensureAIDraft()
	p := a.currentProfile()
	if p == nil {
		a.notifyErr(tr("Add a profile first"))
		return
	}
	normalizeProfileModels(p)
	prof := *p
	prompt := a.promptSystem
	a.aiBusy = true
	a.aiTestMsg = tr("Testing the connection…")
	a.aiTestErr = false
	go func() {
		res, err := a.client.testAI(prof, prompt)
		a.post(func() {
			a.aiBusy = false
			if current := a.currentProfile(); current == nil || current.ID != prof.ID {
				return
			}
			if err != nil {
				a.aiTestErr = true
				a.aiTestMsg = tr("Test failed: %s", err.Error())
				return
			}
			if res.Error != "" {
				a.aiTestErr = true
				a.aiTestMsg = res.Error
				return
			}
			if res.Message != "" {
				a.aiTestMsg = res.Message
			} else if res.Summary != "" {
				a.aiTestMsg = tr("Connected · %s", truncate(res.Summary, 80))
			} else {
				a.aiTestMsg = tr("Connected")
			}
			if !res.Success && res.Success2 {
				a.aiTestErr = false
			}
		})
	}()
}

func (a *App) importAIConfig() {
	a.runAsync(tr("Scanned for local AI configs"), func() error {
		var out map[string]any
		err := a.client.post("/api/ai/import", map[string]any{"source": "auto", "apply": true}, &out)
		if err != nil {
			return err
		}
		a.post(func() {
			a.aiDraft = nil
			a.reloadView("ai")
			a.reloadView("settings")
		})
		return nil
	})
}

func (a *App) aiUsagePanel() {
	if a.aiUsage == nil {
		return
	}
	u := a.aiUsage
	cardSurface(16).Children(func() {
		ui.Column().Style(style.Padding(20, 22), style.Gap(14)).Children(func() {
			ui.Text(tr("Usage over the last 7 days")).Style(style.FontSize(15.5), style.FontWeight(650), style.LetterSpacing(-0.2))
			// Five figures need the full width; a narrow pane shows them two
			// rows deep instead of wrapping half a label.
			figures := []struct{ value, label string }{
				{fmt.Sprint(u.TotalRequests), tr("Requests")},
				{fmt.Sprint(u.FailedRequests), tr("Failed")},
				{humanTokens(u.TotalTokens), "Token"},
				{fmt.Sprintf("$%.4f", u.Cost), tr("Cost")},
				{fmt.Sprintf("%.0f ms", u.AvgLatencyMS), tr("Average latency")},
			}
			if a.contentWidth() < 720 {
				ui.Row().Style(style.Gap(16)).Children(func() {
					for _, f := range figures[:3] {
						usageStat(f.value, f.label)
					}
				})
				ui.Row().Style(style.Gap(16)).Children(func() {
					for _, f := range figures[3:] {
						usageStat(f.value, f.label)
					}
				})
			} else {
				ui.Row().Style(style.Gap(16)).Children(func() {
					for _, f := range figures {
						usageStat(f.value, f.label)
					}
				})
			}
			if len(u.ByDay) > 0 {
				usageChart(u.ByDay)
			}
		})
	})
}

func (a *App) aiCategoriesPanel() {
	if len(a.aiCategories) == 0 {
		return
	}
	cardSurface(16).Children(func() {
		ui.Column().Style(style.Padding(20, 22), style.Gap(12)).Children(func() {
			ui.Text(tr("AI categories")).Style(style.FontSize(15.5), style.FontWeight(650), style.LetterSpacing(-0.2))
			ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
				for _, cat := range a.aiCategories {
					if cat.Count == 0 {
						continue
					}
					name := categoryDisplay(cat.Name)
					b := softChip(fmt.Sprintf("%s · %d", name, cat.Count))
					cat := cat
					if a.filters["ai"].AICategory == cat.Name {
						b = accentChip(fmt.Sprintf("%s · %d", name, cat.Count))
					}
					b.OnClick(a.action(func() {
						if a.filters["ai"].AICategory == cat.Name {
							a.filters["ai"].AICategory = ""
						} else {
							a.filters["ai"].AICategory = cat.Name
						}
						a.reloadItems("ai")
					}))
				}
			})
		})
	})
}

func usageStat(value, label string) {
	ui.Column().Style(style.Gap(2), style.Grow(1)).Children(func() {
		ui.Text(value).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.2))
		ui.Text(label).Style(style.FontSize(11), style.TextColor(textSoft()))
	})
}

func humanTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprint(n)
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// discoverModels asks the provider for its model list. The result becomes the
// checkbox candidates for the current endpoint; the selection stays untouched.
func (a *App) discoverModels() {
	p := a.currentProfile()
	if p == nil {
		a.notifyErr(tr("Add a profile first"))
		return
	}
	provider, baseURL, apiKey, profileID := p.Provider, p.BaseURL, p.APIKey, p.ID
	key := discoverKey(provider, baseURL)
	a.aiDiscoverBusy = true
	a.aiDiscoverErr = false
	a.aiDiscoverMsg = tr("Fetching models from the provider…")
	go func() {
		models, err := a.client.discoverModels(provider, baseURL, apiKey, profileID)
		a.post(func() {
			a.aiDiscoverBusy = false
			if err == nil && len(models) > 0 {
				a.aiDiscovered[key] = models
			}
			current := a.currentProfile()
			if current == nil || current.ID != profileID || discoverKey(current.Provider, current.BaseURL) != key {
				return
			}
			if err != nil {
				a.aiDiscoverErr = true
				a.aiDiscoverMsg = tr("Could not fetch models: %s", err.Error())
				return
			}
			if len(models) == 0 {
				a.aiDiscoverErr = true
				a.aiDiscoverMsg = tr("The provider returned no models")
				return
			}
			a.aiDiscoverErr = false
			a.aiDiscoverMsg = tr("The provider returned %d models. Check the ones you want and save.", len(models))
		})
	}()
}
