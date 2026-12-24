package nativeui

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) sourcesView() ui.Element {
	query, saveQuery := draftSignal(&a.sourceFilterQuery)
	return ui.ScrollView().TrackScroll(a.scrollState("page:sources")).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Padding(24, 30), style.Gap(16)).Children(func() {
			a.errorBanner()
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
			statsBar(
				statItem{Value: fmt.Sprint(len(a.sources)), Label: tr("All sources")},
				statItem{Value: fmt.Sprint(enabled), Label: tr("Enabled")},
				statItem{Value: fmt.Sprint(disabled), Label: tr("Paused")},
				statItem{Value: fmt.Sprint(len(groups)), Label: tr("Groups")},
			)

			fromAlert := len(a.alertSourceIDs) > 0

			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(func() string {
					query.Get()
					if fromAlert {
						return tr("Affected sources")
					}
					if count := len(a.filteredSources()); count != len(a.sources) {
						return tr("Sources (%d / %d)", count, len(a.sources))
					}
					return tr("Sources")
				}).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3), style.Grow(1))
				if !fromAlert {
					quietButtonDisabled(tr("Import"), false).Tooltip(tr("Import sources")).OnClick(a.action(func() {
						go a.pickImportSources()
					}))
					quietButtonDisabled(tr("Export"), len(a.sources) == 0).Tooltip(tr("Export sources")).OnClick(a.action(func() {
						go a.exportSources()
					}))
					label := tr("Run all")
					if a.fetchingAllSources {
						label = orDefault(a.fetchingAllProgress, tr("Fetching…"))
					}
					quietButton(label).Disabled(a.fetchingSources()).OnClick(a.action(func() {
						a.runAllSources()
					}))
				}
			})

			if fromAlert && len(a.filteredSources()) == 0 && a.win != nil && a.loadedView != "sources" {
				ui.Text(tr("Loading…")).Style(style.TextColor(textSoft()))
				return
			}
			if !fromAlert && len(a.sources) == 0 {
				emptyState(tr("No sources yet"), tr("Click “Add source” to create an RSS, API or web-scrape source."))
				return
			}

			a.sourcesFilterBar(query, saveQuery)

			ui.Dynamic(func() {
				query.Get()
				filtered := a.filteredSources()
				if len(filtered) == 0 {
					emptyState(tr("No matching sources"), tr("Try another group, type, status, or clear the filters."))
					return
				}
				flatPanel(func() {
					for i, source := range filtered {
						if i > 0 {
							ui.Divider()
						}
						a.sourceRow(source, fromAlert)
					}
				})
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

func (a *App) sourcesFilterBar(query *ui.Signal[string], saveQuery func()) {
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

	ui.Column().Style(style.Gap(10)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.TextInput(query).OnChange(saveQuery).
				Placeholder(tr("Search sources by name, URL, group or type…")).
				Style(style.Grow(1), style.MinWidth(180)).Label(tr("Search"))

			statusValues := []string{"", "enabled", "paused", "error"}
			statusLabels := []string{tr("All"), tr("Enabled"), tr("Paused"), tr("Issues")}
			statusIdx := 0
			for i, v := range statusValues {
				if v == a.sourceFilterStatus {
					statusIdx = i
					break
				}
			}
			segmentedInput(&statusIdx, statusLabels...).OnChange(a.action(func() {
				a.sourceFilterStatus = statusValues[statusIdx]
			}))
		})

		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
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
			selectInput(&curCatLabel, catLabels).Style(style.MaxWidth(200)).OnChange(a.action(func() {
				for i, l := range catLabels {
					if l == curCatLabel {
						a.sourceFilterCategory = catValues[i]
						break
					}
				}
			}))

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
			selectInput(&curTypeLabel, typeLabels).Style(style.MaxWidth(180)).OnChange(a.action(func() {
				for i, l := range typeLabels {
					if l == curTypeLabel {
						a.sourceFilterType = typeValues[i]
						break
					}
				}
			}))

			ui.Show(func() bool {
				query.Get()
				return a.hasSourceFilters()
			}, func() {
				quietButton(tr("Clear filters")).Style(style.FontSize(11.5)).OnClick(a.action(a.clearSourceFilters))
			})
		})
	})
}

func (a *App) sourceRow(s Source, fromAlert bool) {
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
	row := ui.Column().Style(style.Padding(12, 16), style.Gap(4))
	hovered := ui.NewSignal(false)
	row.OnHover(hovered.Set)
	// The row's actions show on hover, so a list of sources reads as names and
	// schedules rather than a grid of repeated buttons. They keep their place
	// while hidden, so nothing moves as the pointer arrives.
	action := func(label string, danger bool, fn func()) {
		b := quietButton(label).Style(style.FontSize(11))
		if danger {
			b.Style(style.TextColor(style.Palette.Danger))
		}
		b.Style(style.Opacity(func() float32 {
			if fromAlert || hovered.Get() {
				return 1
			}
			return 0.55
		}))
		b.OnClick(a.action(func() {
			fn()
		}))
	}
	row.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(s.Name).Style(style.FontSize(13.5), style.FontWeight(600), style.Grow(1), style.MaxLines(1))
			if s.Category != "" {
				catBtn := ui.ButtonBase().Style(style.Padding(0), style.Cursor(style.CursorPointer)).Children(func() {
					if a.sourceFilterCategory == s.Category {
						accentChip(categoryDisplay(s.Category))
					} else {
						softChip(categoryDisplay(s.Category))
					}
				})
				catBtn.OnClick(a.action(func() {
					if a.sourceFilterCategory == s.Category {
						a.sourceFilterCategory = ""
					} else {
						a.sourceFilterCategory = s.Category
					}
				}))
			}
			typeBtn := ui.ButtonBase().Style(style.Padding(0), style.Cursor(style.CursorPointer)).Children(func() {
				if strings.EqualFold(a.sourceFilterType, s.Type) {
					accentChip(sourceTypeLabel(s.Type))
				} else {
					softChip(sourceTypeLabel(s.Type))
				}
			})
			typeBtn.OnClick(a.action(func() {
				if strings.EqualFold(a.sourceFilterType, s.Type) {
					a.sourceFilterType = ""
				} else {
					a.sourceFilterType = s.Type
				}
			}))
			on := a.sourceEnabled(s)
			_, saving := a.sourceToggles[s.ID]
			switchInput(&on).Label(tr("Enable source %s", s.Name)).Disabled(saving).DimDisabled(false).OnChange(a.action(func() {
				if saving {
					return
				}
				a.toggleSource(s.ID, on)
			}))
		})
		ui.Text(s.URL).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.MaxLines(1), style.Font("monospace"))
		if fromAlert && s.HealthState != "" && s.HealthState != "ok" {
			ui.Text(joinNonEmpty(sourceHealthLabel(s.HealthState), s.HealthMessage)).
				Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger), style.MaxLines(2))
		}
		ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Padding(0, 0, 2, 0)).Children(func() {
			ui.Text(meta).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.Grow(1), style.MaxLines(1))
			action(tr("View items"), false, func() {
				if !a.expandedSubscriptionGroups[s.Category] {
					a.toggleSubscriptionGroup(s.Category)
				}
				a.openSubscription(nil, s.ID)
			})
			action(tr("Fetch now"), false, func() {
				a.runAsync(tr("Fetch finished"), func() error {
					err := a.client.runSource(s.ID)
					a.post(a.refreshAfterFetch)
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
					a.post(func() { a.reloadView("sources") })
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

func (a *App) exportSources() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       tr("Export sources"),
		DefaultPath: fmt.Sprintf("grabby-sources-%s.json", time.Now().Format("20060102-150405")),
		Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || path == "" {
		return
	}
	raw, err := a.client.sourcesExport()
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

func (a *App) pickImportSources() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  a.win,
		Title:   tr("Import sources"),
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
	a.ask(tr("Import sources"), tr("Sources are added or updated by ID, so a local source with the same ID is replaced; captured content is untouched. Bundled JS plugins are installed only when missing, and existing plugins are never overwritten. Source configs may contain plaintext API keys or tokens."), tr("Import"), func() error {
		out, err := a.client.sourcesImport(raw)
		if err != nil {
			return err
		}
		a.post(func() {
			if out.PluginsInstalled > 0 {
				a.pluginsLoaded = false
			}
			a.reloadView("sources")
			if out.SourcesCreated+out.SourcesUpdated > 0 {
				a.notify(tr("Imported %d sources", out.SourcesCreated+out.SourcesUpdated))
			}
			if len(out.Warnings) > 0 {
				a.notifyErr(strings.Join(out.Warnings, "；"))
			}
		})
		return nil
	})
}

func (a *App) toggleSource(id string, enabled bool) {
	if a.sourceToggles == nil {
		a.sourceToggles = make(map[string]bool)
	}
	a.sourceToggles[id] = enabled
	go func() {
		err := a.client.toggleSource(id, enabled)
		a.post(func() {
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
	case "github_issues":
		return "GitHub Issues"
	case "v2ex":
		return "V2EX"
	case "web_scrape":
		return tr("Web page")
	case "api":
		return "API"
	}
	return strings.ToUpper(t)
}

// fetchingSources reports whether any header-initiated source fetch is running.
func (a *App) fetchingSources() bool {
	return a.fetchingAllSources || a.fetchingSourceID != ""
}

// currentSourceID is the specific subscription source in view: the one chosen
// in the sidebar, or the source filter on today/library.
func (a *App) currentSourceID() string {
	if f := a.filters[a.view]; f != nil {
		return f.SourceID
	}
	return ""
}

func (a *App) runCurrentSource(id string) {
	if id == "" || a.fetchingSources() {
		return
	}
	name := a.sourceDisplayName(id)
	a.fetchingSourceID = id
	go func() {
		res, err := a.client.runSourceWithResult(id)
		a.post(func() {
			a.fetchingSourceID = ""
			a.refreshAfterFetch()
			switch {
			case err != nil:
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
			case res.Status == "error":
				a.toasts = append(a.toasts, toastMsg{Text: orDefault(res.Summary, tr("Fetch failed")), Error: true})
			default:
				a.toasts = append(a.toasts, toastMsg{Text: tr("Fetched %s · +%d new · %d updated", name, res.ItemsAdded, res.ItemsUpdated)})
			}
		})
	}()
}

func (a *App) runAllSources() {
	if a.fetchingSources() {
		return
	}
	cachedSources := append([]Source(nil), a.sources...)
	a.fetchingAllSources = true
	a.fetchingAllProgress = tr("Fetching…")
	go func() {
		sources, err := a.client.sources()
		if err != nil {
			if len(cachedSources) == 0 {
				a.post(func() {
					a.fetchingAllSources = false
					a.fetchingAllProgress = ""
					a.notifyErr(err.Error())
				})
				return
			}
			sources = cachedSources
		}
		var enabled []Source
		for _, s := range sources {
			if s.Enabled == 1 {
				enabled = append(enabled, s)
			}
		}
		if len(enabled) == 0 {
			a.post(func() {
				a.sources = sources
				a.fetchingAllSources = false
				a.fetchingAllProgress = ""
				a.notifyErr(tr("No enabled sources"))
			})
			return
		}
		a.post(func() {
			a.sources = sources
			a.fetchingAllProgress = tr("Fetching %d/%d", 0, len(enabled))
			a.toasts = append(a.toasts, toastMsg{Text: tr("Fetching %d sources…", len(enabled))})
		})

		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		var mu sync.Mutex
		var done atomic.Int64
		var totalAdded, totalUpdated, failedCount int
		var firstErr error

		for _, s := range enabled {
			wg.Add(1)
			go func(src Source) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				res, runErr := a.client.runSourceWithResult(src.ID)
				mu.Lock()
				if runErr != nil {
					failedCount++
					if firstErr == nil {
						firstErr = runErr
					}
				} else {
					totalAdded += res.ItemsAdded
					totalUpdated += res.ItemsUpdated
					if res.Status == "error" {
						failedCount++
					}
				}
				mu.Unlock()

				cur := int(done.Add(1))
				a.post(func() {
					if a.fetchingAllSources {
						a.fetchingAllProgress = tr("Fetching %d/%d", cur, len(enabled))
					}
				})
			}(s)
		}
		wg.Wait()

		a.post(func() {
			a.fetchingAllSources = false
			a.fetchingAllProgress = ""
			a.refreshAfterFetch()
			if failedCount > 0 {
				msg := tr("Fetched %d sources · +%d new · %d updated · %d failed", len(enabled), totalAdded, totalUpdated, failedCount)
				if firstErr != nil && failedCount == len(enabled) {
					msg = firstErr.Error()
				}
				a.toasts = append(a.toasts, toastMsg{Text: msg, Error: true})
				return
			}
			a.toasts = append(a.toasts, toastMsg{Text: tr("Fetched %d sources · +%d new · %d updated", len(enabled), totalAdded, totalUpdated)})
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

func (a *App) renderDynamicProviderFields(desc *ProviderDescriptor, advancedOnly bool) {
	if desc == nil {
		return
	}
	for _, field := range desc.ConfigSchema {
		if field.Advanced != advancedOnly {
			continue
		}
		f := field
		ui.Field(tr(f.Label), func() {
			ui.Column().Style(style.Gap(4)).Children(func() {
				switch f.Type {
				case "bool":
					ptr := a.dynBoolPtr(f.Key, f.Default)
					switchInput(ptr)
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
					selectInput(&curLabel, labels).Style(style.MaxWidth(240)).OnChange(a.action(func() {
						for i, l := range labels {
							if l == curLabel && i < len(f.Options) {
								*ptr = f.Options[i].Value
								break
							}
						}
					}))
				default:
					ptr := a.dynStringPtr(f.Key, f.Default)
					w := float32(420)
					if f.Type == "int" {
						w = 140
					}
					key := strings.ToLower(f.Key)
					sensitive := key == "api_key" || key == "apikey" || key == "token" || key == "password" || strings.HasSuffix(key, "_token") || strings.HasSuffix(key, "_secret")
					textInput(ptr).Password(sensitive).Placeholder(tr(f.Placeholder)).Style(style.MaxWidth(w))
				}
				if f.HelpText != "" {
					hint(tr(f.HelpText))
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

func (a *App) sourceDialog() {
	c := ui.Current()
	if a.sourceEditing == nil || !a.sourceDialogOpen {
		return
	}
	f := a.sourceEditing
	editing := a.sourceIsEdit
	wasOpen := a.sourceDialogOpen
	ui.DialogBase(a.dialogOpen(&a.sourceDialogOpen), func(backdrop, panel ui.Element) {
		dialogBackdrop(backdrop)
		dialogChrome(panel, style.Width(func() float32 { return min(640, c.Size().Get().Width-32) }), style.MaxWidth(640))
		ui.Column().Style(style.MinWidth(0), style.Padding(6), style.Gap(12)).Children(func() {
			ui.Text(map[bool]string{true: tr("Edit source"), false: tr("Add source")}[editing]).Style(style.FontSize(20), style.FontWeight(700), style.LetterSpacing(-0.3))
			if desc := a.providerByType(f.Type); desc != nil && !desc.URLRequired {
				hint(tr("Configure this source below. The URL is optional."))
			} else {
				hint(tr("A name and URL are all you need to save. Captured items land in the library and trigger AI analysis."))
			}

			renderForm := func() {
				ui.Field(tr("Name"), func() {
					textInput(&f.Name).Placeholder(tr("e.g. The Verge")).AutoFocus().Style(style.MaxWidth(420))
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
				ui.Field(tr("Type"), func() {
					selectInput(&typeLabel, typeLabels).Style(style.MaxWidth(220)).OnChange(a.action(func() {
						f.Type = typeValues[typeIdxFor(typeLabel, typeLabels)]
						if f.Type == "twitter" && strings.TrimSpace(f.URL) == "" {
							f.URL = "https://x.com/home"
						}
					}))
				})
				activeDesc := a.providerByType(f.Type)
				urlLabel := "URL"
				if activeDesc != nil && !activeDesc.URLRequired {
					urlLabel = tr("URL (optional)")
				}
				ui.Field(urlLabel, func() {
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
					textInput(&f.URL).Placeholder(placeholder).Style(style.MaxWidth(420))
				})
				if !isLegacySourceType(f.Type) && activeDesc != nil {
					a.renderDynamicProviderFields(activeDesc, false)
				}
				if f.Type == "twitter" {
					ui.Field(tr("Filters"), func() {
						ui.Column().Style(style.Gap(6)).Children(func() {
							ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
								ui.Text(tr("Likes ≥")).Style(style.FontSize(12), style.TextColor(textSoft()))
								textInput(&a.sourceMinLikes).Placeholder(tr("e.g. 20")).Style(style.MaxWidth(96))
								ui.Text(tr("Views ≥")).Style(style.FontSize(12), style.TextColor(textSoft()))
								textInput(&a.sourceMinViews).Placeholder(tr("e.g. 100")).Style(style.MaxWidth(110))
							})
							hint(tr("Leave blank for no limit. When both are set a post must meet both, or it is skipped."))
						})
					})
				}
				ui.Field(tr("Topic group"), func() {
					textInput(&f.Category).Placeholder(tr("AI / Tech news / Design")).Style(style.MaxWidth(420))
				})
				if f.Type == "rss" {
					ui.Field(tr("Fetch full text"), func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							switchInput(&a.sourceFullContent)
							hint(tr("When the feed only carries a summary, open the original and save its body. Existing text is not fetched twice."))
						})
					})
				}
				if f.Type == "web_scrape" {
					ui.Field(tr("Follow links on the page"), func() {
						ui.Column().Style(style.Gap(4)).Children(func() {
							switchInput(&a.sourceCrawlLinks)
							hint(tr("Saves each link in the page body as its own article. Navigation, category and image links are skipped."))
						})
					})
				}
				sourceScheduleFields(&f.Schedule, &a.sourceScheduleByField)
				collapsibleInput(tr("Advanced (rarely needed)"), &a.sourceAdvancedOpen, func() {
					ui.Field(tr("Content type"), func() {
						textInput(&f.DefaultCategory).Placeholder("auto / article / blog / podcast / youtube").Style(style.MaxWidth(420))
					})
					if f.Type == "rss" {
						ui.Field(tr("Backfill limit"), func() {
							textInput(&a.sourceMaxBackfill).Placeholder(tr("Default 15")).Style(style.MaxWidth(120))
						})
					}
					if f.Type == "web_scrape" {
						ui.Field(tr("List container"), func() {
							textInput(&a.sourceListSelector).Placeholder(tr("Optional CSS selector, e.g. main or .post-list")).Style(style.MaxWidth(420))
						})
						ui.Field(tr("Article links"), func() {
							textInput(&a.sourceArticleSelector).Placeholder(tr("Optional CSS selector, e.g. a.post-link")).Style(style.MaxWidth(420))
						})
						ui.Field(tr("Link pattern"), func() {
							textInput(&a.sourceArticlePattern).Placeholder(tr("Optional regex, e.g. /news/[^/]+$")).Style(style.MaxWidth(420))
						})
						ui.Field(tr("Items per run"), func() {
							textInput(&a.sourceMaxItems).Placeholder(tr("Default 20")).Style(style.MaxWidth(120))
						})
					}
					if f.Type == "youtube" || f.Type == "podcast" || f.Type == "twitter" {
						maxPlaceholder := tr("Default 10")
						if f.Type == "twitter" {
							maxPlaceholder = tr("Default 40")
						}
						ui.Field(tr("Items per run"), func() {
							textInput(&a.sourceMaxItems).Placeholder(maxPlaceholder).Style(style.MaxWidth(120))
						})
					}
					if !isLegacySourceType(f.Type) && activeDesc != nil {
						a.renderDynamicProviderFields(activeDesc, true)
					}
					ui.Field("ID", func() {
						if editing {
							textInput(&f.ID).ReadOnly(true).Style(style.MaxWidth(420))
						} else {
							textInput(&f.ID).Placeholder(tr("Leave blank to derive it from the name")).Style(style.MaxWidth(420))
						}
					})
				})
			}
			ui.ScrollView().TrackScroll(a.scrollState("source:edit")).
				Style(style.MaxHeight(func() float32 { return c.Size().Get().Height - 206 })).Children(func() {
				ui.Form(renderForm)
			})
			if f.Type == "" {
				f.Type = "rss"
			}

			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				quietButton(tr("Cancel")).OnClick(a.action(func() {
					a.sourceDialogOpen = false
				}))
				primaryButton(tr("Save"), false).OnClick(a.action(func() {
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
						a.post(func() {
							a.reloadView("sources")
							a.reloadView("news")
						})
						return nil
					})
				}))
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

// allSourcesLogID is the sentinel sourceLogsID used by the subscription-page
// fetch log when no specific source is selected. It loads recent runs across
// every source; a real source ID is never "*".
const allSourcesLogID = "*"

func (a *App) openSourceLogs(s Source) {
	a.openFetchLogs(s.ID, s.Name)
}

// openSubscriptionFetchLog opens the fetch log for the source currently in
// view, or every subscription when the view is showing all sources.
func (a *App) openSubscriptionFetchLog() {
	if id := a.currentSourceID(); id != "" {
		a.openFetchLogs(id, a.sourceDisplayName(id))
		return
	}
	a.openFetchLogs(allSourcesLogID, tr("All subscriptions"))
}

func (a *App) openFetchLogs(sourceID, title string) {
	a.cancelLogDetailRefresh()
	a.sourceLogsID = sourceID
	a.sourceLogTitle = title
	a.sourceLogs = nil
	a.sourceLogDetail = nil
	a.sourceLogLoading = 0
	a.sourceLogsRefresh.invalidate()
	a.sourceLogsRefresh.failed = false
	a.sourceLogOpen = true
}

func (a *App) refreshSourceLogs(update func(func())) {
	a.logsDispatch = update
	if !a.sourceLogOpen || a.sourceLogsID == "" {
		if a.sourceLogsRefresh.cancel != nil {
			a.sourceLogsRefresh.cancel()
			a.sourceLogsRefresh.cancel = nil
		}
		return
	}
	id := a.sourceLogsID
	queryID := id
	if id == allSourcesLogID {
		queryID = ""
	}
	refreshSidebarData(&a.sourceLogsRefresh, 5*time.Second, update,
		func() ([]FetchLog, error) { return a.client.logs(queryID) },
		func(logs []FetchLog) {
			if a.sourceLogOpen && a.sourceLogsID == id {
				a.sourceLogs = logs
			}
		},
		func() { a.refreshSourceLogs(update) },
	)
}

func (a *App) openLogDetail(id int64) {
	a.cancelLogDetailRefresh()
	a.sourceLogLoading = id
	a.sourceLogDetail = nil
	a.fetchLogDetail(id, a.sourceLogsID, false)
}

// fetchLogDetail loads a detail view; while the run is still active it keeps
// polling so base tweets and optional article enrichment appear as they land.
func (a *App) fetchLogDetail(id int64, sourceID string, quiet bool) {
	go func() {
		detail, err := a.client.logDetail(id)
		a.post(func() {
			if !a.sourceLogOpen || a.sourceLogsID != sourceID {
				return
			}
			if quiet {
				if a.sourceLogDetail == nil || a.sourceLogDetail.Log.ID != id {
					return
				}
			} else if a.sourceLogLoading != id {
				return
			}
			if err != nil {
				if !quiet {
					a.sourceLogLoading = 0
					a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				} else if a.sourceLogDetail != nil && a.sourceLogDetail.Log.Status == "running" {
					a.scheduleLogDetailRefresh(id, sourceID)
				}
				return
			}
			a.sourceLogLoading = 0
			a.sourceLogDetail = &detail
			if detail.Log.Status == "running" {
				a.scheduleLogDetailRefresh(id, sourceID)
			} else {
				a.cancelLogDetailRefresh()
			}
		})
	}()
}

func (a *App) scheduleLogDetailRefresh(id int64, sourceID string) {
	a.cancelLogDetailRefresh()
	if a.uiContext == nil {
		return
	}
	a.sourceLogDetailCancel = a.uiContext.After(1500*time.Millisecond, func() {
		a.sourceLogDetailCancel = nil
		a.fetchLogDetail(id, sourceID, true)
	})
}

func (a *App) cancelLogDetailRefresh() {
	if a.sourceLogDetailCancel != nil {
		a.sourceLogDetailCancel()
		a.sourceLogDetailCancel = nil
	}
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
	case "deleted":
		return tr("Deleted")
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

func logStatusColor(status string, t *ui.Theme) style.Color {
	switch status {
	case "success", "stored", "updated", "deleted":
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

func (a *App) sourceLogsDialog() {
	if !a.sourceLogOpen {
		return
	}
	c := ui.Current()
	t := c.Theme()
	ui.DialogBase(a.dialogOpen(&a.sourceLogOpen), func(backdrop, panel ui.Element) {
		title := tr("Fetch log · %s", a.sourceLogTitle)
		if a.sourceLogDetail != nil {
			title = tr("Fetch details #%d", a.sourceLogDetail.Log.ID)
		}
		dialogBackdrop(backdrop)
		panel.Label(title)
		dialogChrome(panel,
			style.Width(func() float32 { return c.Size().Get().Width - 32 }),
			style.Height(func() float32 { return c.Size().Get().Height - 48 }),
			style.MinWidth(0), style.MaxWidth(780), style.MaxHeight(620),
			style.Align(style.Stretch), style.Overflow(style.Clip),
		)
		if a.sourceLogDetail == nil {
			a.sourceLogList(t, title)
		} else {
			a.sourceLogDetailView(t, title)
		}
		ui.Divider()
		ui.Row().Style(style.Justify(style.End), style.NoShrink(true)).Children(func() {
			quietButton(tr("Close")).OnClick(a.action(func() {
				a.cancelLogDetailRefresh()
				a.sourceLogLoading = 0
				a.sourceLogOpen = false
				a.sourceLogDetail = nil
			}))
		})
	})
}

func (a *App) sourceLogList(t *ui.Theme, title string) {
	ui.Text(title).Tooltip(title).Style(style.FontSize(18), style.FontWeight(700), style.MaxLines(2), style.NoShrink(true))
	ui.ScrollView().TrackScroll(a.scrollState("source:logs")).
		Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(3)).Children(func() {
			hint(tr("Every manual or scheduled run records its result. Open “Details” to see where each item's text came from, and why items were skipped or failed."))
			if a.sourceLogsRefresh.failed {
				hint(tr("Fetch logs may be out of date"))
			}
			if len(a.sourceLogs) == 0 {
				hint(tr("No logs yet"))
			}
			for _, l := range a.sourceLogs {
				ui.Row().Style(style.Padding(8, 6), style.Gap(12), style.MinWidth(0), style.Align(style.Center)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						ui.Row().Style(style.Gap(10), style.Wrap(true), style.Align(style.Center)).Children(func() {
							ui.Text(logStatusLabel(l.Status)).Style(style.FontSize(11), style.FontWeight(650), style.TextColor(logStatusColor(l.Status, t)))
							ui.Text(l.StartedAt.Local().Format("01-02 15:04")).Style(style.FontSize(11), style.TextColor(textSoft()))
							ui.Text(triggerLabel(l.Trigger)).Style(style.FontSize(11), style.TextColor(textSoft()))
							ui.Textf("+%d / %d", l.ItemsAdded, l.ItemsFound).Style(style.FontSize(11), style.TextColor(textSoft()))
						})
						if summary := firstNonEmptyStr(l.Summary, l.ErrorMessage); summary != "" {
							ui.Text(summary).Tooltip(summary).Style(style.FontSize(11), style.TextColor(textSoft()), style.MinWidth(0), style.MaxLines(2))
						}
					})
					if a.sourceLogLoading == l.ID {
						ui.Text(tr("Loading…")).Style(style.FontSize(11), style.NoShrink(true), style.TextColor(textFaint()))
					} else {
						quietButton(tr("Details")).Style(style.FontSize(11), style.NoShrink(true)).
							OnClick(a.action(func() { a.openLogDetail(l.ID) }))
					}
				})
				ui.Divider()
			}
		})
	})
}

func (a *App) sourceLogDetailView(t *ui.Theme, title string) {
	d := a.sourceLogDetail
	l := d.Log
	ui.Row().Style(style.Gap(10), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		quietButton(tr("← Back")).Style(style.NoShrink(true)).OnClick(a.action(func() {
			a.cancelLogDetailRefresh()
			a.sourceLogLoading = 0
			a.sourceLogDetail = nil
		}))
		ui.Text(title).Tooltip(title).Style(style.FontSize(18), style.FontWeight(700), style.MinWidth(0), style.MaxLines(2), style.Grow(1))
		ui.Text(logStatusLabel(l.Status)).Style(style.FontSize(12), style.FontWeight(650), style.TextColor(logStatusColor(l.Status, t)))
	})
	ui.ScrollView().TrackScroll(a.scrollState("source:log-detail")).
		Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
			meta := joinNonEmpty(
				tr("%s trigger", triggerLabel(l.Trigger)),
				tr("Started %s", l.StartedAt.Local().Format("01-02 15:04:05")),
			)
			if l.FinishedAt != nil {
				meta = joinNonEmpty(meta, tr("Finished %s", l.FinishedAt.Local().Format("15:04:05")))
			}
			meta = joinNonEmpty(meta, tr("Added %d · Completed %d · Skipped %d · Failed %d",
				l.ItemsAdded, l.ItemsUpdated, l.ItemsSkipped, l.ItemsFailed))
			ui.Text(meta).Style(style.FontSize(11), style.TextColor(textFaint()))
			if l.Summary != "" {
				ui.Text(l.Summary).Style(style.FontSize(11.5), style.TextColor(textSoft()))
			}
			if l.ErrorMessage != "" {
				ui.Text(l.ErrorMessage).Style(style.FontSize(11), style.TextColor(t.Danger))
			}
			if len(d.Items) == 0 {
				hint(tr("This run has no per-item details (an older log, or no items were found)."))
			}
			for _, it := range d.Items {
				a.sourceLogItemRow(t, it)
			}
		})
	})
}

func (a *App) sourceLogItemRow(t *ui.Theme, it FetchLogItem) {
	ui.Column().Style(style.Padding(10, 12), style.Gap(4), style.MinWidth(0), style.BorderColor(t.Border), style.Radius(8), style.BorderWidth(1)).Children(func() {
		ui.Text(firstNonEmptyStr(it.Title, it.URL)).Style(style.FontSize(12.5), style.FontWeight(600), style.MinWidth(0))
		ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
			ui.Text(logStatusLabel(it.Status)).Style(style.FontSize(10.5), style.FontWeight(650), style.TextColor(logStatusColor(it.Status, t)))
			if it.ItemID > 0 {
				softChip(tr("Item #%d", it.ItemID))
			}
			if it.Category != "" {
				softChip(it.Category)
			}
		})
		if it.URL != "" && it.Title != "" {
			ui.Text(it.URL).Style(style.FontSize(10), style.TextColor(textFaint()), style.Font("monospace"), style.MinWidth(0))
		}
		if it.Reason != "" {
			reason := it.Reason
			if it.ErrorStage != "" {
				reason = "[" + it.ErrorStage + "] " + reason
			}
			ui.Text(reason).Style(style.FontSize(10.5), style.TextColor(textSoft()), style.MinWidth(0))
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
				line += " · " + txt.Reason
			}
			ui.Text(line).Style(style.FontSize(10.5), style.TextColor(logStatusColor(txt.Status, t)), style.MinWidth(0))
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
