package nativeui

import (
	"encoding/json"
	"fmt"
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

			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("Sources")).FontSize(17).FontWeight(650).LetterSpacing(-0.3).Grow(1)
				if quietButton(c, tr("Run all")).Clicked() {
					a.runAllSources()
				}
			})

			if len(a.sources) == 0 {
				emptyState(c, tr("No sources yet"), tr("Click “Add source” to create an RSS, API or web-scrape source."))
				return
			}

			flatPanel(c, func() {
				for i, s := range a.sources {
					if i > 0 {
						ui.Divider(c)
					}
					a.sourceRow(c, s)
				}
			})
		})
	})
}

func (a *App) sourceRow(c *ui.Context, s Source) {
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
		if !hovered {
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
				softChip(c, categoryDisplay(s.Category))
			}
			softChip(c, sourceTypeLabel(s.Type))
			on := a.sourceEnabled(s)
			_, saving := a.sourceToggles[s.ID]
			if ui.Switch(c, &on).Label(tr("Enable source %s", s.Name)).Disabled(saving).DimDisabled(false).Changed() && !saving {
				a.toggleSource(s.ID, on)
			}
		})
		ui.Text(c, s.URL).FontSize(10.5).TextColor(textFaint(c)).MaxLines(1).Font("monospace")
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
				a.runAsync(tr("Fetching %s", s.Name), func() error { return a.client.runSource(s.ID) })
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
			if firstErr != nil {
				a.toasts = append(a.toasts, toastMsg{Text: firstErr.Error(), Error: true})
				return
			}
			a.toasts = append(a.toasts, toastMsg{Text: fmt.Sprintf(trn(len(enabled), "Started fetching %d source", "Started fetching %d sources"), len(enabled))})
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
		form = SourceForm{Type: "rss", Schedule: "0 * * * *", DefaultCategory: "auto", Config: "{}"}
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
	for k, v := range cfg {
		switch k {
		case "full_content", "fetch_full_via_scrape", "crawl_links", "list_selector",
			"article_link_selector", "article_url_pattern", "max_items", "max_backfill",
			"min_likes", "min_views":
			continue
		}
		a.sourceConfigExtra[k] = v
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

			ui.Form(c, func() {
				ui.Field(c, tr("Name"), func() {
					ui.TextInput(c, &f.Name).AutoFocus().Placeholder(tr("e.g. The Verge")).MaxWidth(420)
				})
				typeIdx := 0
				typeValues := []string{"rss", "twitter", "podcast", "youtube", "api", "web_scrape"}
				for i, v := range typeValues {
					if f.Type == v {
						typeIdx = i
						break
					}
				}
				typeLabels := []string{"RSS", tr("Twitter / X"), tr("Podcast"), tr("Video"), "API", tr("Web page / article")}
				typeLabel := typeLabels[typeIdx]
				ui.Field(c, tr("Type"), func() {
					if ui.Select(c, &typeLabel, typeLabels).MaxWidth(200).Changed() {
						f.Type = typeValues[typeIdxFor(typeLabel, typeLabels)]
						if f.Type == "twitter" && strings.TrimSpace(f.URL) == "" {
							f.URL = "https://x.com/home"
						}
					}
				})
				ui.Field(c, "URL", func() {
					placeholder := "https://example.com/feed.xml"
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
					ui.TextInput(c, &f.URL).Placeholder(placeholder).MaxWidth(420)
				})
				if f.Type == "twitter" {
					ui.Field(c, tr("Fetch frequency"), func() {
						presetValues := []string{"0 * * * *", "0 */2 * * *", "0 */4 * * *", "0 */6 * * *", "0 9 * * *"}
						presetLabels := []string{tr("Every hour"), tr("Every 2 hours"), tr("Every 4 hours"), tr("Every 6 hours"), tr("Daily at 09:00")}
						customLabel := tr("Custom (advanced)")
						curLabel := customLabel
						for i, v := range presetValues {
							if strings.TrimSpace(f.Schedule) == v {
								curLabel = presetLabels[i]
								break
							}
						}
						options := append([]string(nil), presetLabels...)
						if curLabel == customLabel {
							options = append(options, curLabel)
						}
						ui.Column(c).Gap(4).Children(func() {
							if ui.Select(c, &curLabel, options).MaxWidth(200).Changed() {
								for i, l := range presetLabels {
									if l == curLabel {
										f.Schedule = presetValues[i]
										break
									}
								}
							}
							hint(c, tr("Fetches the X timeline through the connected browser extension on schedule, then triggers AI scoring."))
						})
					})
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
				ui.Collapsible(c, tr("Advanced (rarely needed)"), &a.sourceAdvancedOpen, func() {
					ui.Field(c, tr("Schedule"), func() {
						ui.TextInput(c, &f.Schedule).Placeholder("0 * * * *").Font("monospace").MaxWidth(200)
					})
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
					ui.Field(c, "ID", func() {
						if editing {
							ui.TextInput(c, &f.ID).ReadOnly(true).MaxWidth(420)
						} else {
							ui.TextInput(c, &f.ID).Placeholder(tr("Leave blank to derive it from the name")).MaxWidth(420)
						}
					})
				})
			})
			if f.Type == "" {
				f.Type = "rss"
			}

			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if quietButton(c, tr("Cancel")).Clicked() {
					a.sourceDialogOpen = false
				}
				if primaryButton(c, tr("Save"), false).Clicked() {
					if strings.TrimSpace(f.Name) == "" || strings.TrimSpace(f.URL) == "" {
						a.notifyErr(tr("A name and URL are required"))
						return
					}
					if f.Schedule == "" {
						f.Schedule = "0 * * * *"
					}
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

func (a *App) openSourceLogs(s Source) {
	a.sourceLogTitle = s.Name
	a.sourceLogs = nil
	a.sourceLogDetail = nil
	a.sourceLogOpen = true
	go func() {
		logs, err := a.client.logs(s.ID)
		a.win.Update(func() {
			if err != nil {
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				return
			}
			a.sourceLogs = logs
		})
	}()
}

func (a *App) openLogDetail(id int64) {
	a.sourceLogLoading = id
	a.sourceLogDetail = nil
	go func() {
		detail, err := a.client.logDetail(id)
		a.win.Update(func() {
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
