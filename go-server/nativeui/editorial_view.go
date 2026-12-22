package nativeui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"go-server/internal/domain/curation"
)

func orange() s.Color { return s.LightDark(s.Hex("#c94c0a"), s.Hex("#ff9859")) }
func warm() s.Color   { return s.LightDark(s.Hex("#fff5e9"), s.Hex("#3a2a20")) }
func metaLabel(label string) {
	ui.Text(label).Style(s.TextColor(textSoft()), s.FontSize(11.5), s.MaxLines(1))
}
func (a *App) editorialHeader(narrow bool) {
	d := &a.desk
	deskRow(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			deskTitle(tr("All topics · %d", len(d.visible())))
			metaLabel(d.scopeText() + " · " + d.outputText())
		})
		quietButtonDisabled(tr("Generate ideas"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(a.makeIdeas))
	})
	if !narrow {
		a.platformCards()
	}
}
func platformCardTitle(p string) string {
	if p == "Web" {
		return tr("RSS & Feeds")
	}
	return p
}

func (a *App) itemSourceLabel(it Item, m curation.Metrics) string {
	if m.Platform != "Web" && m.Platform != "" {
		return m.Platform
	}
	for _, src := range a.sources {
		if src.ID == it.SourceID && src.Type != "" {
			return sourceTypeLabel(src.Type)
		}
	}
	return "RSS"
}

func (a *App) platformCards() {
	d := &a.desk
	ui.Row().Style(s.Gap(8)).Children(func() {
		for _, p := range []string{"X", "YouTube", "TikTok", "Reddit", "小红书", "抖音", "Web"} {
			n := 0
			top := 0
			metric := tr("items")
			for _, t := range d.topics {
				for _, it := range t.items {
					m := curation.ReadMetrics(it.Metadata, it.URL)
					if m.Platform != p {
						continue
					}
					n++
					switch p {
					case "小红书":
						top = max(top, m.Saves)
						metric = tr("saves")
					case "Reddit":
						top = max(top, m.Score)
						metric = tr("points")
					default:
						top = max(top, m.Views)
						metric = tr("views")
					}
				}
			}
			btn := ui.ButtonBase().Style(s.Grow(1), s.Width(0), s.MinWidth(0), s.Radius(10), s.Padding(10, 12), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Disabled(n == 0)
			if d.platform == p {
				btn.Style(s.BorderColor(orange()), s.Background(warm()))
			}
			btn.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(platformCardTitle(p)).Style(s.FontWeight(650), s.FontSize(13))
					value := "—"
					note := tr("No matches")
					if n > 0 {
						value = fmt.Sprint(n)
						note = tr("Matching items")
					}
					if top > 0 {
						value = formatCount(top)
						note = tr("Peak %s · %d items", metric, n)
					}
					ui.Text(value).Style(s.FontWeight(700), s.FontSize(19), s.MaxLines(1))
					metaLabel(note)
				})
			}).OnClick(a.action(func() {
				d.filterTopics(func() {
					if d.platform == p {
						d.platform = ""
					} else {
						d.platform = p
					}
					d.onlyIdeas = false
				})
			}))
		}
	})
}
func (a *App) editorialFilters(narrow bool) {
	d := &a.desk
	labels := []string{tr("Top"), tr("Growing"), tr("Multi-source"), tr("Benchmark"), tr("Unwritten"), tr("Latest"), tr("Starred"), tr("Cross-platform"), tr("Accelerating"), tr("Last six hours")}
	if narrow || a.contentWidth() < 1100 {
		label := labels[d.filter]
		selectInput(&label, labels).Style(s.Width(120)).OnChange(a.action(func() {
			for i, v := range labels {
				if v == label {
					d.filterTopics(func() { d.filter = i; d.onlyIdeas = false; d.platform = "" })
				}
			}
		}))
	} else {
		for i, v := range labels {
			pill(v, d.filter == i && !d.onlyIdeas).OnClick(a.action(func() { d.filterTopics(func() { d.filter = i; d.onlyIdeas = false; d.platform = "" }) }))
		}
	}
	if r := d.latestIdeas(); r != nil {
		pill(tr("Ideas"), d.onlyIdeas).OnClick(a.action(func() { d.filterTopics(func() { d.onlyIdeas = !d.onlyIdeas; d.filter = 0; d.platform = "" }) }))
	}
	ui.Box().Style(s.Grow(1))
}
func (a *App) editorialEntry(i int, t deskTopic) {
	d := &a.desk
	it := t.items[0]
	title := orDefault(it.Title, it.URL)
	p := d.pitch(t)
	if p != nil {
		title = p.Title
	}
	b := ui.ButtonBase().Style(s.Radius(10), s.Padding(12, 10), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0)), s.Hover(s.Background(s.Palette.SurfaceHover)))
	if i == d.selected {
		b.Style(s.Background(s.Palette.Surface), s.BorderColor(orange().Alpha(.55)))
	}
	b.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Width(28), s.Gap(3), s.Align(s.Center)).Children(func() {
				ui.Text(fmt.Sprint(i+1)).Style(s.FontSize(18), s.FontWeight(700))
				ui.Text(d.rankDelta(t)).Style(s.FontSize(11), s.TextColor(orange()))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text(title).Style(s.FontSize(14), s.FontWeight(650), s.MaxLines(2))
				deskRow(func() {
					if t.status != "" {
						softChip(stageLabels()[stageIndex(t.status)])
					} else if t.accelerating {
						accentChip(tr("Accelerating"))
					} else if len(t.risingPlatforms) > 1 {
						accentChip(tr("%d platforms growing", len(t.risingPlatforms)))
					} else if t.boost > 0 {
						accentChip(tr("Benchmark"))
					} else if t.rising() {
						accentChip(tr("Growing"))
					} else if p != nil {
						softChip(formatName(p.Format))
					}
					m := curation.ReadMetrics(it.Metadata, it.URL)
					label := fmt.Sprintf("%s · %s · %s", a.itemSourceLabel(it, m), tr("%d sources (%d independent) · %d items", t.sources, t.independent(), len(t.items)), timeAgo(t.latest))
					if stats := metricText(m); stats != "" {
						label += " · " + stats
					}
					ui.Text(label).Style(s.TextColor(textSoft()), s.FontSize(11.5), s.MaxLines(1), s.Grow(1), s.MinWidth(0))
				})
				if !d.allTopics {
					hint(d.dailyReason(t))
					return
				}
				ui.Box().Style(s.Height(4), s.Radius(2), s.Background(s.Palette.Border)).Children(func() {
					ui.Box().Style(s.Height(4), s.Width(s.Percent(min(float32(100), float32(t.score)*100/100))), s.Radius(2), s.Background(orange()))
				})
			})
			if !d.allTopics {
				return
			}
			ui.Text(fmt.Sprint(t.score)).Style(s.FontWeight(700), s.FontSize(18), s.TextColor(orange()))
		})
	}).OnClick(a.action(func() { d.selected = i; d.detail = true }))
}
func formatName(f string) string {
	return map[string]string{"post": tr("Short post"), "article": tr("Full article"), "script": tr("Video script"), "outline": tr("Outline")}[f]
}
func (a *App) editorialDetail(t deskTopic) {
	d := &a.desk
	first := t.items[0]
	p := d.pitch(t)
	title := orDefault(first.Title, first.URL)
	if p != nil {
		title = p.Title
	}
	deskTitle(title)
	ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Width(s.Fill)).Children(func() {
		if p != nil {
			softChip(formatName(p.Format))
		}
		if t.engagement > 0 {
			metaLabel(tr("Within-platform activity +%d", t.engagement))
		}
		ui.Spacer().Style(s.Grow(1), s.MinWidth(8))
		if t.status == "ignored" || t.status == "done" {
			softChip(stageLabels()[stageIndex(t.status)])
			quietButton(tr("Return to pending")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Padding(3, 8), s.FontSize(11.5)).Disabled(d.marking).OnClick(a.action(func() { a.markDeskTopic(t, "") }))
		} else {
			adopted := t.status == "adopted"
			checkboxInput(&adopted, tr("Adopt topic")).Disabled(d.marking).OnChange(a.action(func() {
				if adopted {
					a.markDeskTopic(t, "adopted")
				} else {
					a.markDeskTopic(t, "")
				}
			}))
			quietButtonDisabled(tr("Save as template"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Padding(3, 8), s.FontSize(11.5)).Tooltip(tr("Extract the reusable writing skeleton from the lead post into your template library.")).OnClick(a.action(func() {
				a.extractTemplateFromItem(first.ID, orDefault(orDefault(d.target, d.active.Brief.Platform), "X"), "")
			}))
			quietButton(tr("Mark topic done")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Padding(3, 8), s.FontSize(11.5)).Disabled(d.marking).OnClick(a.action(func() { a.markDeskTopic(t, "done") }))
			quietButton(tr("Ignore topic")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Padding(3, 8), s.FontSize(11.5)).Disabled(d.marking).OnClick(a.action(func() { a.markDeskTopic(t, "ignored") }))
		}
	})
	ui.Column().Style(s.Padding(12), s.Gap(5), s.Radius(10), s.Background(warm()), s.BorderWidth(0, 0, 0, 3), s.BorderColor(orange())).Children(func() {
		ui.Text(tr("Why this topic")).Style(s.FontWeight(650), s.FontSize(13), s.TextColor(orange()))
		ui.Text(d.why(t)).Style(s.FontSize(13), s.LineHeight(1.45))
	})
	growthDetails(t)
	a.deskNeeds(t)
	if p != nil {
		deskTitle(tr("Writing angles"))
		for _, angle := range p.Angles {
			angle := angle
			btn := ui.ButtonBase().Style(s.Padding(8, 10), s.Radius(8), s.Background(bgSubtle()), s.Hover(s.Background(s.Palette.SurfaceHover)))
			if d.angleID == first.ID && d.angle == angle {
				btn.Style(s.Background(warm()), s.BorderWidth(1), s.BorderColor(orange().Alpha(0.45)))
			}
			btn.Children(func() { ui.Text(angle).Style(s.Width(s.Fill), s.MaxLines(3), s.FontSize(13)) }).OnClick(a.action(func() { d.angleID = first.ID; d.angle = angle }))
		}
		hint(tr("Opening: %s", p.Hook))
	} else {
		deskRow(func() {
			hint(tr("Generate ideas above for suggested angles and opening lines."))
		})
	}
	deskTitle(tr("Representative posts"))
	for _, it := range t.items[:min(len(t.items), 3)] {
		a.deskReference(it)
		if stats := metricText(curation.ReadMetrics(it.Metadata, it.URL)); stats != "" {
			metaLabel(stats)
		}
		if text := cleanSummary(it.DisplaySummary()); text != "" {
			hint(truncate(text, 115))
		}
		if len(t.items) > 1 {
			itID := it.ID
			quietButton(tr("Split into own topic")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11), s.Padding(2, 7)).Tooltip(tr("Keep this item as its own topic if it was grouped with a different story.")).OnClick(a.action(func() { a.splitTopicItem(itID) }))
		}
	}
	for _, r := range d.results {
		if r.Format == "needs" && len(r.Evidence) > 0 && r.Evidence[0].ID == first.ID {
			deskTitle(tr("Audience questions"))
			hint(truncate(r.Draft, 250))
			break
		}
	}
	metaLabel(tr("Sources %d · Quality %d · Freshness %d · Spread %d · Growth %d · Cross-platform %d", t.sourceScore, t.quality, t.recency, t.velocity, t.momentum, t.crossScore))
	if len(t.items) > 3 {
		deskTitle(tr("More sources"))
		for _, it := range t.items[3:] {
			a.deskReference(it)
			if len(t.items) > 1 {
				itID := it.ID
				quietButton(tr("Split into own topic")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11), s.Padding(2, 7)).OnClick(a.action(func() { a.splitTopicItem(itID) }))
			}
		}
	}
	if len(d.topics) > 1 {
		ui.Divider()
		deskRow(func() {
			ui.Text(tr("Wrong grouping? Split an item above, or merge this topic into another:")).Style(s.FontSize(11.5), s.TextColor(textSoft()), s.Grow(1), s.MinWidth(0))
			var labels []string
			var ids []int64
			curLabel := ""
			for _, other := range d.topics {
				if len(other.items) == 0 || other.items[0].ID == first.ID {
					continue
				}
				label := fmt.Sprintf("#%d · %s", other.rank, truncate(orDefault(other.items[0].Title, other.items[0].URL), 34))
				labels = append(labels, label)
				ids = append(ids, other.items[0].ID)
				if other.items[0].ID == d.mergeTargetID {
					curLabel = label
				}
			}
			if len(labels) == 0 {
				return
			}
			if curLabel == "" {
				curLabel = labels[0]
				d.mergeTargetID = ids[0]
			}
			selectInput(&curLabel, labels).Style(s.Width(230)).OnChange(a.action(func() {
				for i, label := range labels {
					if label == curLabel {
						d.mergeTargetID = ids[i]
						return
					}
				}
			}))
			quietButtonDisabled(tr("Merge into this topic"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11.5)).Tooltip(tr("Merge this topic's items with the selected topic so they appear as one story.")).OnClick(a.action(func() {
				var targetIDs []int64
				for _, other := range d.topics {
					if len(other.items) > 0 && other.items[0].ID == d.mergeTargetID {
						targetIDs = other.ids()
						break
					}
				}
				if len(targetIDs) == 0 {
					return
				}
				combined := append(append([]int64(nil), t.ids()...), targetIDs...)
				a.mergeTopicItems(combined)
			}))
		})
	}
}

func (a *App) writingBar(t deskTopic) {
	d := &a.desk
	id, n := d.noteFor(t)
	ui.Column().Style(s.Padding(10, 14), s.Gap(7), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		textInput(&n.body).MaxLength(1200).Placeholder(tr("My take / hands-on notes (optional, woven into the draft as first-hand input)")).OnChange(a.action(func() { a.queueNote(id, n) }))
		if n.body != "" {
			metaLabel(tr("Topic notes · %d/1200 · auto-save", len([]rune(n.body))))
		}
		ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
			target := orDefault(orDefault(a.desk.target, d.active.Brief.Platform), "X")
			if target != "X" && target != "小红书" && target != "公众号" {
				target = "X"
			}
			selectInput(&target, []string{"X", "小红书", "公众号"}).Style(s.Width(90)).OnChange(a.action(func() {
				if a.desk.target != target {
					a.desk.target = target
					a.desk.templateID = ""
				}
			}))
			tplIDs := []string{""}
			tplLabels := []string{tr("Default structure")}
			templates := d.templates
			if len(templates) == 0 {
				templates = curation.BuiltinTemplates()
			}
			for _, tpl := range templates {
				if tpl.Platform != "" && tpl.Platform != target {
					continue
				}
				label := tpl.Name
				if !tpl.Builtin {
					label = "★ " + label
				}
				tplIDs = append(tplIDs, tpl.ID)
				tplLabels = append(tplLabels, label)
			}
			tplIdx := 0
			for i, id := range tplIDs {
				if id == a.desk.templateID {
					tplIdx = i
					break
				}
			}
			tplLabel := tplLabels[tplIdx]
			selectInput(&tplLabel, tplLabels).Style(s.Width(136)).OnChange(a.action(func() {
				for i, l := range tplLabels {
					if l == tplLabel {
						a.desk.templateID = tplIDs[i]
						return
					}
				}
			}))
			toneValues := []string{"", "crisp", "friendly", "sharp"}
			toneLabels := []string{tr("Default tone"), tr("Crisp"), tr("Friendly"), tr("Sharp")}
			toneIdx := 0
			for i, v := range toneValues {
				if v == a.desk.tone {
					toneIdx = i
					break
				}
			}
			toneLabel := toneLabels[toneIdx]
			selectInput(&toneLabel, toneLabels).Style(s.Width(104)).OnChange(a.action(func() {
				for i, l := range toneLabels {
					if l == toneLabel {
						a.desk.tone = toneValues[i]
						return
					}
				}
			}))
			sb := ui.PrimarySplitButton(tr("Write post"))
			sb.Group.Disabled(d.taskBusy())
			sb.Button.OnClick(a.action(func() { a.writeDesk(t, "post") }))
			sb.Arrow.PopoverMenuButton(func(m *ui.Menu) {
				articleLabel := tr("Write article")
				if target == "X" {
					articleLabel = tr("Write thread (X)")
				}
				m.Item(articleLabel).OnClick(a.action(func() { a.writeDesk(t, "article") }))
				m.Item(tr("Write script")).OnClick(a.action(func() { a.writeDesk(t, "script") }))
				m.Item(tr("Outline")).OnClick(a.action(func() { a.writeDesk(t, "outline") }))
			})
			quietButton(tr("Write manually")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr("Create a blank draft linked to this topic and its source links without calling AI.")).Disabled(d.managing).OnClick(a.action(func() {
				ev := make([]curation.Evidence, 0, len(t.items))
				for _, it := range t.items[:min(5, len(t.items))] {
					ev = append(ev, curation.Evidence{ID: it.ID, Title: it.Title, URL: it.URL, Source: it.OriginSource})
				}
				a.createManualTopicDraft(orDefault(t.items[0].Title, t.items[0].URL), "", n.body, ev)
			}))
		})
		metaLabel(tr("Sends excerpts from the first %d items, your notes, and your goal to the configured AI.", min(len(t.items), 8)))
	})
}
