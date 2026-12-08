package nativeui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *App) sourcesView(c *ui.Context) ui.Element {
	return ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(24, 30).Gap(16).Children(func() {
			a.errorBanner(c)
			enabled, disabled := 0, 0
			groups := map[string]struct{}{}
			for _, s := range a.sources {
				if a.sourceEnabled(s) {
					enabled++
				} else {
					disabled++
				}
				if s.Category != "" {
					groups[s.Category] = struct{}{}
				}
			}
			statsBar(c,
				statItem{Value: fmt.Sprint(len(a.sources)), Label: tr("All sources")},
				statItem{Value: fmt.Sprint(enabled), Label: tr("Enabled")},
				statItem{Value: fmt.Sprint(disabled), Label: tr("Paused")},
				statItem{Value: fmt.Sprint(len(groups)), Label: tr("Groups")},
			)

			filtered := a.filteredSources()
			fromAlert := len(a.alertSourceIDs) > 0

			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				title := tr("Sources")
				if fromAlert {
					title = tr("Affected sources")
				} else if len(filtered) != len(a.sources) {
					title = fmt.Sprintf(tr("Sources (%d / %d)"), len(filtered), len(a.sources))
				}
				ui.Text(c, title).FontSize(17).FontWeight(650).LetterSpacing(-0.3).Grow(1)
				if !fromAlert && quietButton(c, tr("Run all")).Clicked() {
					a.runAllSources()
				}
			})

			if fromAlert && len(filtered) == 0 && a.win != nil && a.loadedView != "sources" {
				ui.Text(c, tr("Loading…")).TextColor(textSoft(c))
				return
			}
			if !fromAlert && len(a.sources) == 0 {
				emptyState(c, tr("No sources yet"), tr("Click “Add source” to create an RSS, API or web-scrape source."))
				return
			}

			a.sourcesFilterBar(c)

			if len(filtered) == 0 {
				emptyState(c, tr("No matching sources"), tr("Try another group, type, status, or clear the filters."))
				return
			}

			flatPanel(c, func() {
				for i, s := range filtered {
					if i > 0 {
						ui.Divider(c)
					}
					a.sourceRow(c, s, fromAlert)
				}
			})
		})
	})
}

func (a *App) viewAffectedSources() {
	a.clearSourceFilters()
	a.alertSourceIDs = make(map[string]struct{}, len(a.unhealthySources))
	for _, source := range a.unhealthySources {
		a.alertSourceIDs[source.ID] = struct{}{}
	}
	a.navigate("sources")
}

func (a *App) hasSourceFilters() bool {
	return len(a.alertSourceIDs) > 0 || strings.TrimSpace(a.sourceFilterQuery) != "" ||
		a.sourceFilterStatus != "" ||
		a.sourceFilterCategory != "" ||
		a.sourceFilterType != ""
}

func (a *App) clearSourceFilters() {
	a.alertSourceIDs = nil
	a.sourceFilterQuery = ""
	a.sourceFilterStatus = ""
	a.sourceFilterCategory = ""
	a.sourceFilterType = ""
}

func (a *App) sourceIsUnhealthy(s Source) bool {
	if s.HealthState != "" && s.HealthState != "ok" {
		return true
	}
	if s.LastFetchStatus != nil && *s.LastFetchStatus == "error" {
		return true
	}
	return false
}

func sourceHealthLabel(state string) string {
	switch state {
	case "auth_expired":
		return tr("login expired")
	case "error":
		return tr("Fetch failed")
	default:
		return tr("Source warning")
	}
}

func (a *App) filteredSources() []Source {
	q := strings.ToLower(strings.TrimSpace(a.sourceFilterQuery))
	out := make([]Source, 0, len(a.sources))
	for _, s := range a.sources {
		if len(a.alertSourceIDs) > 0 {
			if _, listed := a.alertSourceIDs[s.ID]; !listed {
				continue
			}
		}
		switch a.sourceFilterStatus {
		case "enabled":
			if !a.sourceEnabled(s) {
				continue
			}
		case "paused":
			if a.sourceEnabled(s) {
				continue
			}
		case "error":
			if !a.sourceIsUnhealthy(s) {
				continue
			}
		}
		if a.sourceFilterCategory != "" {
			if a.sourceFilterCategory == "__ungrouped__" {
				if strings.TrimSpace(s.Category) != "" {
					continue
				}
			} else if s.Category != a.sourceFilterCategory {
				continue
			}
		}
		if a.sourceFilterType != "" && !strings.EqualFold(s.Type, a.sourceFilterType) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{
				s.Name, s.URL, s.Category, s.Type, sourceTypeLabel(s.Type), s.DefaultCategory,
			}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

func (a *App) sourcesFilterBar(c *ui.Context) {
	// Collect unique groups and types present in current sources.
	catSet := map[string]struct{}{}
	hasUngrouped := false
	typeSet := map[string]struct{}{}
	for _, s := range a.sources {
		if strings.TrimSpace(s.Category) == "" {
			hasUngrouped = true
		} else {
			catSet[s.Category] = struct{}{}
		}
		if strings.TrimSpace(s.Type) != "" {
			typeSet[s.Type] = struct{}{}
		}
	}
	cats := make([]string, 0, len(catSet))
	for k := range catSet {
		cats = append(cats, k)
	}
	sort.Strings(cats)

	types := make([]string, 0, len(typeSet))
	for k := range typeSet {
		types = append(types, k)
	}
	sort.Strings(types)

	ui.Column(c).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.sourceFilterQuery).
				Placeholder(tr("Search sources by name, URL, group or type…")).
				Grow(1).MinWidth(180)

			statusValues := []string{"", "enabled", "paused", "error"}
			statusLabels := []string{tr("All"), tr("Enabled"), tr("Paused"), tr("Issues")}
			statusIdx := 0
			for i, v := range statusValues {
				if v == a.sourceFilterStatus {
					statusIdx = i
					break
				}
			}
			if ui.Segmented(c, &statusIdx, statusLabels...).Changed() {
				a.sourceFilterStatus = statusValues[statusIdx]
			}
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			// Group dropdown
			catValues := []string{""}
			catLabels := []string{tr("All groups")}
			for _, cat := range cats {
				catValues = append(catValues, cat)
				catLabels = append(catLabels, categoryDisplay(cat))
			}
			if hasUngrouped {
				catValues = append(catValues, "__ungrouped__")
				catLabels = append(catLabels, tr("Ungrouped"))
			}
			curCatLabel := catLabels[0]
			for i, v := range catValues {
				if v == a.sourceFilterCategory {
					curCatLabel = catLabels[i]
					break
				}
			}
			if ui.Select(c, &curCatLabel, catLabels).MaxWidth(200).Changed() {
				for i, l := range catLabels {
					if l == curCatLabel {
						a.sourceFilterCategory = catValues[i]
						break
					}
				}
			}

			// Type dropdown
			typeValues := []string{""}
			typeLabels := []string{tr("All types")}
			for _, tp := range types {
				typeValues = append(typeValues, tp)
				typeLabels = append(typeLabels, sourceTypeLabel(tp))
			}
			curTypeLabel := typeLabels[0]
			for i, v := range typeValues {
				if v == a.sourceFilterType {
					curTypeLabel = typeLabels[i]
					break
				}
			}
			if ui.Select(c, &curTypeLabel, typeLabels).MaxWidth(180).Changed() {
				for i, l := range typeLabels {
					if l == curTypeLabel {
						a.sourceFilterType = typeValues[i]
						break
					}
				}
			}

			if a.hasSourceFilters() {
				if quietButton(c, tr("Clear filters")).FontSize(11.5).Clicked() {
					a.clearSourceFilters()
				}
			}
		})
	})
}

func (a *App) sourceRow(c *ui.Context, s Source, fromAlert bool) {
	t := c.Theme()
	meta := joinNonEmpty(tr("Schedule %s", orDefault(s.Schedule, "—")), tr("Default type %s", orDefault(s.DefaultCategory, "auto")))
	if total, unread := a.sourceContentCount(s.ID); total > 0 {
		if unread > 0 {
			meta = joinNonEmpty(meta, tr("%d items · %d unread", total, unread))
		} else {
			meta = joinNonEmpty(meta, tr("%d items", total))
		}
	}
	if s.LastFetchAt != nil {
		status := ""
		if s.LastFetchStatus != nil {
			status = logStatusLabel(*s.LastFetchStatus)
		}
		meta = joinNonEmpty(meta, tr("Last fetch %s", timeAgo(*s.LastFetchAt)), status)
	}
	row := ui.Column(c).Padding(12, 16).Gap(4)
	hovered := row.Hovered()
	// The row's actions show on hover, so a list of sources reads as names and
	// schedules rather than a grid of repeated buttons. They keep their place
	// while hidden, so nothing moves as the pointer arrives.
	action := func(label string, danger bool, fn func()) {
		b := quietButton(c, label).FontSize(11)
		if danger {
			b.TextColor(t.Danger)
		}
		if !hovered && !fromAlert {
			b.Opacity(0.55)
		}
		if b.Clicked() {
			fn()
		}
	}
	row.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, s.Name).FontSize(13.5).FontWeight(600).Grow(1).MaxLines(1)
			if s.Category != "" {
				catBtn := ui.ButtonBase(c).Padding(0).Cursor(ui.CursorPointer).Children(func() {
					if a.sourceFilterCategory == s.Category {
						accentChip(c, categoryDisplay(s.Category))
					} else {
						softChip(c, categoryDisplay(s.Category))
					}
				})
				if catBtn.Clicked() {
					if a.sourceFilterCategory == s.Category {
						a.sourceFilterCategory = ""
					} else {
						a.sourceFilterCategory = s.Category
					}
				}
			}
			typeBtn := ui.ButtonBase(c).Padding(0).Cursor(ui.CursorPointer).Children(func() {
				if strings.EqualFold(a.sourceFilterType, s.Type) {
					accentChip(c, sourceTypeLabel(s.Type))
				} else {
					softChip(c, sourceTypeLabel(s.Type))
				}
			})
			if typeBtn.Clicked() {
				if strings.EqualFold(a.sourceFilterType, s.Type) {
					a.sourceFilterType = ""
				} else {
					a.sourceFilterType = s.Type
				}
			}
			on := a.sourceEnabled(s)
			_, saving := a.sourceToggles[s.ID]
			if ui.Switch(c, &on).Label(tr("Enable source %s", s.Name)).Disabled(saving).DimDisabled(false).Changed() && !saving {
				a.toggleSource(s.ID, on)
			}
		})
		ui.Text(c, s.URL).FontSize(10.5).TextColor(textFaint(c)).MaxLines(1).Font("monospace")
		if fromAlert && s.HealthState != "" && s.HealthState != "ok" {
			ui.Text(c, joinNonEmpty(sourceHealthLabel(s.HealthState), s.HealthMessage)).
				FontSize(11.5).TextColor(t.Danger).MaxLines(2)
		}
		ui.Row(c).Gap(2).AlignItems(ui.Center).Padding(0, 0, 2, 0).Children(func() {
			ui.Text(c, meta).FontSize(10.5).TextColor(textFaint(c)).Grow(1).MaxLines(1)
			action(tr("View items"), false, func() {
				f := newFilter()
				f.SourceID = s.ID
				a.filters["library"] = f
				a.searchDraft = ""
				a.navigate("library")
				a.reloadView("library")
			})
			action(tr("Fetch now"), false, func() {
				a.runAsync(tr("Fetch finished"), func() error {
					err := a.client.runSource(s.ID)
					a.win.Update(a.refreshAfterFetch)
					return err
				})
			})
			action(tr("Logs"), false, func() { a.openSourceLogs(s) })
			action(tr("Edit"), false, func() { a.openSourceDialog(&s) })
			action(tr("Delete"), true, func() {
				a.ask(tr("Delete source"), tr("“%s” will be deleted. Items already captured are kept.", s.Name), tr("Delete"), func() error {
					if err := a.client.deleteSource(s.ID); err != nil {
						return err
					}
					a.win.Update(func() { a.reloadView("sources") })
					return nil
				})
			})
		})
	})
}

func (a *App) sourceEnabled(s Source) bool {
	if enabled, saving := a.sourceToggles[s.ID]; saving {
		return enabled
	}
	return s.Enabled == 1
}

func (a *App) toggleSource(id string, enabled bool) {
	if a.sourceToggles == nil {
		a.sourceToggles = make(map[string]bool)
	}
	a.sourceToggles[id] = enabled
	go func() {
		err := a.client.toggleSource(id, enabled)
		a.win.Update(func() {
			delete(a.sourceToggles, id)
			if err != nil {
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				return
			}

			for i := range a.sources {
				if a.sources[i].ID == id {
					a.sources[i].Enabled = 0
					if enabled {
						a.sources[i].Enabled = 1
					}
					break
				}
			}
			// Invalidate a list fetch that could still return the pre-toggle value.
			if a.loading == "sources" || a.loading == "news" {
				a.seq++
				a.loading = ""
				a.ensureData()
			}
		})
	}()
}

func sourceTypeLabel(t string) string {
	switch t {
	case "podcast":
		return tr("Podcast")
	case "youtube":
		return tr("Video")
	case "twitter":
		return tr("Twitter / X")
	case "reddit":
		return "Reddit"
	case "xiaohongshu":
		return tr("Xiaohongshu")
	case "github_trending":
		return "GitHub Trending"
	case "github_releases":
		return "GitHub Releases"
	case "web_scrape":
		return tr("Web page")
	case "api":
		return "API"
	}
	return strings.ToUpper(t)
}

func (a *App) runAllSources() {
	var enabled []Source
	for _, s := range a.sources {
		if s.Enabled == 1 {
			enabled = append(enabled, s)
		}
	}
	if len(enabled) == 0 {
		a.notifyErr(tr("No enabled sources"))
		return
	}
	go func() {
		var firstErr error
		for _, s := range enabled {
			if err := a.client.runSource(s.ID); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		a.win.Update(func() {
			a.refreshAfterFetch()
			if firstErr != nil {
				a.toasts = append(a.toasts, toastMsg{Text: firstErr.Error(), Error: true})
				return
			}
			a.toasts = append(a.toasts, toastMsg{Text: fmt.Sprintf(trn(len(enabled), "Finished fetching %d source", "Finished fetching %d sources"), len(enabled))})
		})
	}()
}

func (a *App) openSourceDialog(existing *Source) {
	var form SourceForm
	if existing != nil {
		form = SourceForm{
			ID: existing.ID, Name: existing.Name, Type: existing.Type, URL: existing.URL,
			Schedule: existing.Schedule, DefaultCategory: existing.DefaultCategory,
			Config: existing.Config, Category: existing.Category,
		}
	} else {
		form = SourceForm{Type: "rss", Schedule: defaultSourceSchedule, DefaultCategory: "auto", Config: "{}"}
	}
	a.loadSourceConfigDraft(form.Config)
	a.sourceEditing = &form
	a.sourceIsEdit = existing != nil
	a.sourceDialogOpen = true
}

func (a *App) loadSourceConfigDraft(raw string) {
	cfg := map[string]any{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	full := false
	if b, ok := cfg["full_content"].(bool); ok && b {
		full = true
	}
	if b, ok := cfg["fetch_full_via_scrape"].(bool); ok && b {
		full = true
	}
	a.sourceFullContent = full
	a.sourceListSelector = configString(cfg, "list_selector")
	a.sourceArticleSelector = configString(cfg, "article_link_selector")
	a.sourceArticlePattern = configString(cfg, "article_url_pattern")
	// Older sources expressed list mode only through selectors. Treat those as
	// "crawl links" so the simple switch reflects what the source actually does.
	crawl, _ := cfg["crawl_links"].(bool)
	if a.sourceListSelector != "" || a.sourceArticleSelector != "" || a.sourceArticlePattern != "" {
		crawl = true
	}
	a.sourceCrawlLinks = crawl
	a.sourceAdvancedOpen = false
	a.sourceScheduleByField = false
	a.sourceMaxItems = ""
	if n, ok := cfg["max_items"].(float64); ok && n > 0 {
		a.sourceMaxItems = fmt.Sprint(int(n))
	}
	a.sourceMaxBackfill = ""
	if n, ok := cfg["max_backfill"].(float64); ok && n > 0 {
		a.sourceMaxBackfill = fmt.Sprint(int(n))
	}
	a.sourceMinLikes = ""
	if n, ok := cfg["min_likes"].(float64); ok && n > 0 {
		a.sourceMinLikes = fmt.Sprint(int(n))
	}
	a.sourceMinViews = ""
	if n, ok := cfg["min_views"].(float64); ok && n > 0 {
		a.sourceMinViews = fmt.Sprint(int(n))
	}
	// Preserve keys the form does not expose (headers, transcribe_audio, ...).
	a.sourceConfigExtra = map[string]any{}
	a.sourceDynStrings = map[string]*string{}
	a.sourceDynBools = map[string]*bool{}
	for k, v := range cfg {
		switch tv := v.(type) {
		case bool:
			b := tv
			a.sourceDynBools[k] = &b
		case float64:
			s := fmt.Sprint(int(tv))
			a.sourceDynStrings[k] = &s
		case string:
			s := tv
			a.sourceDynStrings[k] = &s
		}
		switch k {
		case "full_content", "fetch_full_via_scrape", "crawl_links", "list_selector",
			"article_link_selector", "article_url_pattern", "max_items", "max_backfill",
			"min_likes", "min_views":
			continue
		}
		a.sourceConfigExtra[k] = v
	}
}

func (a *App) providerByType(typ string) *ProviderDescriptor {
	for i := range a.providers {
		if strings.EqualFold(a.providers[i].Type, typ) {
			return &a.providers[i]
		}
	}
	return nil
}

func (a *App) dynStringPtr(key string, def any) *string {
	if a.sourceDynStrings == nil {
		a.sourceDynStrings = map[string]*string{}
	}
	if ptr, ok := a.sourceDynStrings[key]; ok {
		return ptr
	}
	val := ""
	if def != nil {
		val = fmt.Sprint(def)
	}
	a.sourceDynStrings[key] = &val
	return &val
}

func (a *App) dynBoolPtr(key string, def any) *bool {
	if a.sourceDynBools == nil {
		a.sourceDynBools = map[string]*bool{}
	}
	if ptr, ok := a.sourceDynBools[key]; ok {
		return ptr
	}
	val, _ := def.(bool)
	a.sourceDynBools[key] = &val
	return &val
}

func isLegacySourceType(typ string) bool {
	switch typ {
	case "rss", "twitter", "podcast", "youtube", "api", "web_scrape":
		return true
	}
	return false
}

func (a *App) renderDynamicProviderFields(c *ui.Context, desc *ProviderDescriptor, advancedOnly bool) {
	if desc == nil {
		return
	}
	for _, field := range desc.ConfigSchema {
		if field.Advanced != advancedOnly {
			continue
		}
		f := field
		ui.Field(c, tr(f.Label), func() {
			ui.Column(c).Gap(4).Children(func() {
				switch f.Type {
				case "bool":
					ptr := a.dynBoolPtr(f.Key, f.Default)
					ui.Switch(c, ptr)
				case "select":
					ptr := a.dynStringPtr(f.Key, f.Default)
					if *ptr == "" && len(f.Options) > 0 {
						*ptr = f.Options[0].Value
					}
					labels := make([]string, len(f.Options))
					curLabel := ""
					for i, opt := range f.Options {
						labels[i] = tr(opt.Label)
						if opt.Value == *ptr {
							curLabel = labels[i]
						}
					}
					if curLabel == "" && len(labels) > 0 {
						curLabel = labels[0]
					}
					if ui.Select(c, &curLabel, labels).MaxWidth(240).Changed() {
						for i, l := range labels {
							if l == curLabel && i < len(f.Options) {
								*ptr = f.Options[i].Value
								break
							}
						}
					}
				default:
					ptr := a.dynStringPtr(f.Key, f.Default)
					w := float32(420)
					if f.Type == "int" {
						w = 140
					}
					ui.TextInput(c, ptr).Placeholder(tr(f.Placeholder)).MaxWidth(w)
				}
				if f.HelpText != "" {
					hint(c, tr(f.HelpText))
				}
			})
		})
	}
}

func configString(cfg map[string]any, key string) string {
	s, _ := cfg[key].(string)
	return strings.TrimSpace(s)
}

func (a *App) buildSourceConfig() string {
	cfg := map[string]any{}
	for k, v := range a.sourceConfigExtra {
		cfg[k] = v
	}
	cfg["full_content"] = a.sourceFullContent
	cfg["fetch_full_via_scrape"] = a.sourceFullContent
	if a.sourceCrawlLinks {
		cfg["crawl_links"] = true
	}
	if v := strings.TrimSpace(a.sourceListSelector); v != "" {
		cfg["list_selector"] = v
	}
	if v := strings.TrimSpace(a.sourceArticleSelector); v != "" {
		cfg["article_link_selector"] = v
	}
	if v := strings.TrimSpace(a.sourceArticlePattern); v != "" {
		cfg["article_url_pattern"] = v
	}
	if v := strings.TrimSpace(a.sourceMaxItems); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg["max_items"] = n
		}
	}
	if v := strings.TrimSpace(a.sourceMaxBackfill); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg["max_backfill"] = n
		}
	}
	if v := strings.TrimSpace(a.sourceMinLikes); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg["min_likes"] = n
		}
	}
	if v := strings.TrimSpace(a.sourceMinViews); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg["min_views"] = n
		}
	}
	if a.sourceEditing != nil && !isLegacySourceType(a.sourceEditing.Type) {
		if desc := a.providerByType(a.sourceEditing.Type); desc != nil {
			for _, f := range desc.ConfigSchema {
				switch f.Type {
				case "bool":
					if ptr, ok := a.sourceDynBools[f.Key]; ok && ptr != nil {
						cfg[f.Key] = *ptr
					}
				case "int":
					if ptr, ok := a.sourceDynStrings[f.Key]; ok && ptr != nil {
						if n, err := strconv.Atoi(strings.TrimSpace(*ptr)); err == nil && n > 0 {
							cfg[f.Key] = n
						}
					}
				default:
					if ptr, ok := a.sourceDynStrings[f.Key]; ok && ptr != nil {
						if v := strings.TrimSpace(*ptr); v != "" {
							cfg[f.Key] = v
						}
					}
				}
			}
		}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (a *App) sourceDialog(c *ui.Context) {
	if a.sourceEditing == nil {
		return
	}
	f := a.sourceEditing
	editing := a.sourceIsEdit
	wasOpen := a.sourceDialogOpen
	ui.Modal(c, &a.sourceDialogOpen, func() {
		ui.Column(c).MinWidth(560).MaxWidth(640).Padding(6).Gap(16).Children(func() {
			ui.Text(c, map[bool]string{true: tr("Edit source"), false: tr("Add source")}[editing]).FontSize(20).FontWeight(700).LetterSpacing(-0.3)
			hint(c, tr("A name and URL are all you need to save. Captured items land in the library and trigger AI analysis."))

			renderForm := func() {
				ui.Field(c, tr("Name"), func() {
					ui.TextInput(c, &f.Name).AutoFocus().Placeholder(tr("e.g. The Verge")).MaxWidth(420)
				})
				typeValues := []string{"rss", "twitter", "podcast", "youtube", "reddit", "xiaohongshu", "api", "web_scrape"}
				typeLabels := []string{"RSS", tr("Twitter / X"), tr("Podcast"), tr("Video"), "Reddit", tr("Xiaohongshu"), "API", tr("Web page / article")}
				if len(a.providers) > 0 {
					typeValues = make([]string, len(a.providers))
					typeLabels = make([]string, len(a.providers))
					for i, p := range a.providers {
						typeValues[i] = p.Type
						typeLabels[i] = tr(p.Name)
					}
				}
				typeIdx := 0
				for i, v := range typeValues {
					if f.Type == v {
						typeIdx = i
						break
					}
				}
				typeLabel := typeLabels[typeIdx]
				ui.Field(c, tr("Type"), func() {
					if ui.Select(c, &typeLabel, typeLabels).MaxWidth(220).Changed() {
						f.Type = typeValues[typeIdxFor(typeLabel, typeLabels)]
						if f.Type == "twitter" && strings.TrimSpace(f.URL) == "" {
							f.URL = "https://x.com/home"
						}
					}
				})
				activeDesc := a.providerByType(f.Type)
				urlLabel := "URL"
				if activeDesc != nil && !activeDesc.URLRequired {
					urlLabel = tr("URL (optional)")
				}
				ui.Field(c, urlLabel, func() {
					placeholder := "https://example.com/feed.xml"
					if activeDesc != nil && activeDesc.URLPlaceholder != "" {
						placeholder = tr(activeDesc.URLPlaceholder)
					} else {
						switch f.Type {
						case "twitter":
							placeholder = tr("https://x.com/home (home timeline, search or likes page)")
						case "youtube":
							placeholder = tr("https://www.youtube.com/@handle/videos or a channel ID")
						case "podcast":
							placeholder = "https://podcasts.example.com/feed.rss"
						case "web_scrape":
							placeholder = tr("https://example.com/news or a single article URL")
						}
					}
					ui.TextInput(c, &f.URL).Placeholder(placeholder).MaxWidth(420)
				})
				if !isLegacySourceType(f.Type) && activeDesc != nil {
					a.renderDynamicProviderFields(c, activeDesc, false)
				}
				if f.Type == "twitter" {
					ui.Field(c, tr("Filters"), func() {
						ui.Column(c).Gap(6).Children(func() {
							ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
								ui.Text(c, tr("Likes ≥")).FontSize(12).TextColor(textSoft(c))
								ui.TextInput(c, &a.sourceMinLikes).Placeholder(tr("e.g. 20")).MaxWidth(96)
								ui.Text(c, tr("Views ≥")).FontSize(12).TextColor(textSoft(c))
								ui.TextInput(c, &a.sourceMinViews).Placeholder(tr("e.g. 100")).MaxWidth(110)
							})
							hint(c, tr("Leave blank for no limit. When both are set a post must meet both, or it is skipped."))
						})
					})
				}
				ui.Field(c, tr("Topic group"), func() {
					ui.TextInput(c, &f.Category).Placeholder(tr("AI / Tech news / Design")).MaxWidth(420)
				})
				if f.Type == "rss" {
					ui.Field(c, tr("Fetch full text"), func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Switch(c, &a.sourceFullContent)
							hint(c, tr("When the feed only carries a summary, open the original and save its body. Existing text is not fetched twice."))
						})
					})
				}
				if f.Type == "web_scrape" {
					ui.Field(c, tr("Follow links on the page"), func() {
						ui.Column(c).Gap(4).Children(func() {
							ui.Switch(c, &a.sourceCrawlLinks)
							hint(c, tr("Saves each link in the page body as its own article. Navigation, category and image links are skipped."))
						})
					})
				}
				sourceScheduleFields(c, &f.Schedule, &a.sourceScheduleByField)
				ui.Collapsible(c, tr("Advanced (rarely needed)"), &a.sourceAdvancedOpen, func() {
					ui.Field(c, tr("Content type"), func() {
						ui.TextInput(c, &f.DefaultCategory).Placeholder("auto / article / blog / podcast / youtube").MaxWidth(420)
					})
					if f.Type == "rss" {
						ui.Field(c, tr("Backfill limit"), func() {
							ui.TextInput(c, &a.sourceMaxBackfill).Placeholder(tr("Default 15")).MaxWidth(120)
						})
					}
					if f.Type == "web_scrape" {
						ui.Field(c, tr("List container"), func() {
							ui.TextInput(c, &a.sourceListSelector).Placeholder(tr("Optional CSS selector, e.g. main or .post-list")).MaxWidth(420)
						})
						ui.Field(c, tr("Article links"), func() {
							ui.TextInput(c, &a.sourceArticleSelector).Placeholder(tr("Optional CSS selector, e.g. a.post-link")).MaxWidth(420)
						})
						ui.Field(c, tr("Link pattern"), func() {
							ui.TextInput(c, &a.sourceArticlePattern).Placeholder(tr("Optional regex, e.g. /news/[^/]+$")).MaxWidth(420)
						})
						ui.Field(c, tr("Items per run"), func() {
							ui.TextInput(c, &a.sourceMaxItems).Placeholder(tr("Default 20")).MaxWidth(120)
						})
					}
					if f.Type == "youtube" || f.Type == "podcast" || f.Type == "twitter" {
						maxPlaceholder := tr("Default 10")
						if f.Type == "twitter" {
							maxPlaceholder = tr("Default 40")
						}
						ui.Field(c, tr("Items per run"), func() {
							ui.TextInput(c, &a.sourceMaxItems).Placeholder(maxPlaceholder).MaxWidth(120)
						})
					}
					if !isLegacySourceType(f.Type) && activeDesc != nil {
						a.renderDynamicProviderFields(c, activeDesc, true)
					}
					ui.Field(c, "ID", func() {
						if editing {
							ui.TextInput(c, &f.ID).ReadOnly(true).MaxWidth(420)
						} else {
							ui.TextInput(c, &f.ID).Placeholder(tr("Leave blank to derive it from the name")).MaxWidth(420)
						}
					})
				})
			}
			_, windowHeight := c.Size()
			ui.Scroll(c).MaxHeight(windowHeight - 180).Children(func() {
				ui.Form(c, renderForm)
			})
			if f.Type == "" {
				f.Type = "rss"
			}

			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if quietButton(c, tr("Cancel")).Clicked() {
					a.sourceDialogOpen = false
				}
				if primaryButton(c, tr("Save"), false).Clicked() {
					urlReq := true
					if desc := a.providerByType(f.Type); desc != nil {
						urlReq = desc.URLRequired
					}
					if strings.TrimSpace(f.Name) == "" || (urlReq && strings.TrimSpace(f.URL) == "") {
						if urlReq {
							a.notifyErr(tr("A name and URL are required"))
						} else {
							a.notifyErr(tr("A name is required"))
						}
						return
					}
					schedule := normalizedSourceSchedule(f.Schedule)
					if _, err := parseSourceSchedule(schedule); err != nil {
						a.notifyErr(tr("Enter a valid Cron expression."))
						return
					}
					f.Schedule = schedule
					if f.ID == "" {
						f.ID = slugify(f.Name)
					}
					f.Config = a.buildSourceConfig()
					form := *f
					wasEditing := editing
					a.sourceDialogOpen = false
					a.sourceEditing = nil
					a.runAsync(tr("Source saved"), func() error {
						if err := a.client.saveSource(form, wasEditing); err != nil {
							return err
						}
						a.win.Update(func() {
							a.reloadView("sources")
							a.reloadView("news")
						})
						return nil
					})
				}
			})
		})
	})
	if wasOpen && !a.sourceDialogOpen {
		a.sourceEditing = nil
	}
}

func typeIdxFor(label string, labels []string) int {
	for i, l := range labels {
		if l == label {
			return i
		}
	}
	return 0
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r >= 0x4e00 && r <= 0x9fff:
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	id := strings.Trim(b.String(), "-")
	if id == "" {
		id = fmt.Sprintf("source-%d", time.Now().Unix()%1000000)
	}
	return id
}

func (a *App) refreshAfterFetch() {
	a.refreshContentAfterWrite()
	a.sourceLogsRefresh.invalidate()
}

func (a *App) openSourceLogs(s Source) {
	a.sourceLogsID = s.ID
	a.sourceLogTitle = s.Name
	a.sourceLogs = nil
	a.sourceLogDetail = nil
	a.sourceLogLoading = 0
	a.sourceLogsRefresh.invalidate()
	a.sourceLogsRefresh.failed = false
	a.sourceLogOpen = true
}

func (a *App) refreshSourceLogs(c *ui.Context, update func(func())) {
	if !a.sourceLogOpen || a.sourceLogsID == "" {
		return
	}
	id := a.sourceLogsID
	refreshSidebarData(c, &a.sourceLogsRefresh, 5*time.Second, update,
		func() ([]FetchLog, error) { return a.client.logs(id) },
		func(logs []FetchLog) { a.sourceLogs = logs },
	)
}

func (a *App) openLogDetail(id int64) {
	a.sourceLogLoading = id
	a.sourceLogDetail = nil
	sourceID := a.sourceLogsID
	go func() {
		detail, err := a.client.logDetail(id)
		a.win.Update(func() {
			if !a.sourceLogOpen || a.sourceLogsID != sourceID || a.sourceLogLoading != id {
				return
			}
			a.sourceLogLoading = 0
			if err != nil {
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				return
			}
			a.sourceLogDetail = &detail
		})
	}()
}

func logStatusLabel(status string) string {
	switch status {
	case "success":
		return tr("Success")
	case "partial":
		return tr("Partial")
	case "error", "failed":
		return tr("Failed")
	case "running":
		return tr("Running")
	case "pending":
		return tr("Processing")
	case "not_modified":
		return tr("Feed unchanged")
	case "no_new_items":
		return tr("No new items")
	case "skipped":
		return tr("Skipped")
	case "stored":
		return tr("Saved")
	case "updated":
		return tr("Updated")
	case "kept_existing":
		return tr("Kept existing")
	case "no_public_text":
		return tr("No public text")
	case "not_attempted":
		return tr("Not attempted")
	case "unverified":
		return tr("Unverified")
	}
	return status
}

func logStatusColor(status string, t *ui.Theme) ui.Color {
	switch status {
	case "success", "stored", "updated":
		return t.Success
	case "partial", "not_modified", "no_new_items", "kept_existing", "skipped",
		"no_public_text", "unverified", "not_attempted":
		return t.Warning
	case "error", "failed":
		return t.Danger
	}
	return t.TextMuted
}

func triggerLabel(trigger string) string {
	switch trigger {
	case "scheduled":
		return tr("Scheduled")
	case "manual":
		return tr("Manual")
	}
	return orDefault(trigger, tr("Manual"))
}

func (a *App) sourceLogsDialog(c *ui.Context) {
	if !a.sourceLogOpen {
		return
	}
	t := c.Theme()
	ui.Modal(c, &a.sourceLogOpen, func() {
		if a.sourceLogDetail != nil {
			a.sourceLogDetailView(c, t)
			return
		}
		ui.Column(c).Width(720).MaxHeight(560).Gap(10).Children(func() {
			ui.Text(c, tr("Fetch log · %s", a.sourceLogTitle)).FontSize(18).FontWeight(700).LetterSpacing(-0.2)
			hint(c, tr("Every manual or scheduled run records its result. Open “Details” to see where each item's text came from, and why items were skipped or failed."))
			if a.sourceLogsRefresh.failed {
				hint(c, tr("Fetch logs may be out of date"))
			}
			if len(a.sourceLogs) == 0 {
				hint(c, tr("No logs yet"))
			} else {
				ui.Scroll(c).Height(400).Children(func() {
					ui.Column(c).Gap(1).Children(func() {
						for _, l := range a.sourceLogs {
							ui.Row(c).Padding(7, 8).Gap(10).AlignItems(ui.Center).Children(func() {
								ui.Text(c, logStatusLabel(l.Status)).FontSize(11).FontWeight(650).
									TextColor(logStatusColor(l.Status, t)).Width(72)
								ui.Text(c, l.StartedAt.Local().Format("01-02 15:04")).FontSize(11).TextColor(textSoft(c)).Width(84)
								ui.Text(c, triggerLabel(l.Trigger)).FontSize(11).TextColor(textSoft(c)).Width(32)
								ui.Text(c, fmt.Sprintf("+%d / %d", l.ItemsAdded, l.ItemsFound)).FontSize(11).TextColor(textSoft(c)).Width(70)
								ui.Text(c, truncate(firstNonEmptyStr(l.Summary, l.ErrorMessage), 70)).FontSize(11).
									TextColor(textSoft(c)).Grow(1).MaxLines(1)
								if a.sourceLogLoading == l.ID {
									ui.Text(c, tr("Loading…")).FontSize(11).TextColor(textFaint(c))
								} else if quietButton(c, tr("Details")).FontSize(11).Clicked() {
									a.openLogDetail(l.ID)
								}
							})
							ui.Divider(c)
						}
					})
				})
			}
			ui.Row(c).Justify(ui.End).Children(func() {
				if quietButton(c, tr("Close")).Clicked() {
					a.sourceLogOpen = false
				}
			})
		})
	})
}

func (a *App) sourceLogDetailView(c *ui.Context, t *ui.Theme) {
	d := a.sourceLogDetail
	l := d.Log
	ui.Column(c).Width(760).MaxHeight(600).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if quietButton(c, tr("← Back")).Clicked() {
				a.sourceLogDetail = nil
				return
			}
			ui.Text(c, tr("Fetch details #%d", l.ID)).FontSize(18).FontWeight(700).LetterSpacing(-0.2)
			ui.Text(c, logStatusLabel(l.Status)).FontSize(12).FontWeight(650).TextColor(logStatusColor(l.Status, t))
		})
		meta := joinNonEmpty(
			tr("%s trigger", triggerLabel(l.Trigger)),
			tr("Started %s", l.StartedAt.Local().Format("01-02 15:04:05")),
		)
		if l.FinishedAt != nil {
			meta = joinNonEmpty(meta, tr("Finished %s", l.FinishedAt.Local().Format("15:04:05")))
		}
		meta = joinNonEmpty(meta, tr("Added %d · Completed %d · Skipped %d · Failed %d",
			l.ItemsAdded, l.ItemsUpdated, l.ItemsSkipped, l.ItemsFailed))
		ui.Text(c, meta).FontSize(11).TextColor(textFaint(c))
		if l.Summary != "" {
			ui.Text(c, l.Summary).FontSize(11.5).TextColor(textSoft(c))
		}
		if l.ErrorMessage != "" {
			ui.Text(c, l.ErrorMessage).FontSize(11).TextColor(t.Danger).MaxLines(3)
		}
		if len(d.Items) == 0 {
			hint(c, tr("This run has no per-item details (an older log, or no items were found)."))
		} else {
			ui.Scroll(c).Height(430).Children(func() {
				ui.Column(c).Gap(8).Children(func() {
					for _, it := range d.Items {
						a.sourceLogItemRow(c, t, it)
					}
				})
			})
		}
		ui.Row(c).Justify(ui.End).Children(func() {
			if quietButton(c, tr("Close")).Clicked() {
				a.sourceLogOpen = false
				a.sourceLogDetail = nil
			}
		})
	})
}

func (a *App) sourceLogItemRow(c *ui.Context, t *ui.Theme, it FetchLogItem) {
	ui.Column(c).Padding(10, 12).Gap(3).BorderWidth(1, 1, 1, 1).BorderColor(t.Border).Radius(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, logStatusLabel(it.Status)).FontSize(10.5).FontWeight(650).
				TextColor(logStatusColor(it.Status, t)).Width(70)
			ui.Text(c, firstNonEmptyStr(it.Title, it.URL)).FontSize(12.5).FontWeight(600).Grow(1).MaxLines(2)
			if it.ItemID > 0 {
				softChip(c, tr("Item #%d", it.ItemID))
			}
			if it.Category != "" {
				softChip(c, it.Category)
			}
		})
		if it.URL != "" {
			ui.Text(c, it.URL).FontSize(10).TextColor(textFaint(c)).Font("monospace").MaxLines(1)
		}
		if it.Reason != "" {
			reason := it.Reason
			if it.ErrorStage != "" {
				reason = "[" + it.ErrorStage + "] " + reason
			}
			ui.Text(c, reason).FontSize(10.5).TextColor(textSoft(c)).MaxLines(3)
		}
		for _, txt := range it.Texts {
			parts := []string{txt.Kind + ": " + logStatusLabel(txt.Status)}
			if txt.Source != "" {
				parts = append(parts, txt.Source)
			}
			if txt.Chars > 0 {
				parts = append(parts, tr("%d characters", txt.Chars))
			}
			if txt.Language != "" {
				parts = append(parts, txt.Language)
			}
			line := strings.Join(parts, " · ")
			if txt.Stage != "" {
				line += " · " + tr("stage %s", txt.Stage)
			}
			if txt.Reason != "" {
				line += " · " + truncate(txt.Reason, 140)
			}
			ui.Text(c, line).FontSize(10.5).TextColor(logStatusColor(txt.Status, t)).MaxLines(2)
		}
	})
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
