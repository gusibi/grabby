package nativeui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-server/internal/domain/curation"
)

func (a *App) applyAIToolsPreset() {
	w := &a.desk.draft
	if w.Name == "" {
		w.Name = tr("AI tools radar")
	}
	if w.Goal == "" {
		w.Goal = tr("Introduce new AI tools and practical workflows to developers.")
	}
	w.Feed = ""
	w.Brief.Groups = nil
	w.Brief.SourceIDs = nil
	for _, name := range a.stats.SourceCategories {
		if strings.EqualFold(name, "AI") || name == "最新工具" {
			w.Brief.Groups = append(w.Brief.Groups, name)
		}
	}
	w.Brief.Include = "AI 工具,AI工具,AI tool,Agent,Claude Code,Codex,Cursor,AI 编程,AI 视频,AI coding,工作流,开源工具,MCP,AI 助手"
	w.Brief.Exclude = "财报,融资,人事变动,体育赛事"
	w.Brief.Hours = 24
	a.desk.scopeAdvanced = true
}

func (a *App) applyIndustryPreset() {
	w := &a.desk.draft
	if w.Name == "" {
		w.Name = tr("Industry trend radar")
	}
	if w.Goal == "" {
		w.Goal = tr("Spot early industry shifts, product launches, and high-signal deep dives.")
	}
	w.Feed = ""
	w.Brief.Groups = nil
	w.Brief.SourceIDs = nil
	w.Brief.Include = ""
	w.Brief.Exclude = "招聘,抽奖,广告"
	w.Brief.Hours = 72
}

func (a *App) editorialPreset() {
	ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
		quietButton(tr("Use AI tools preset")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(a.applyAIToolsPreset))
		quietButton(tr("Use industry preset")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(a.applyIndustryPreset))
	})
}

func (a *App) applyScorePreset(weights curation.ScoreWeights) {
	a.desk.draft.Brief.Weights = &weights
}

func weightSlider(label, desc string, value *float64) {
	signal, save := draftSignal(value)
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(550), s.Grow(1))
			ui.Text(func() string { return fmt.Sprintf("%.1f×", signal.Get()) }).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Accent))
		})
		ui.StepSlider(signal, 0, curation.MaxScoreWeight, 0.5).Label(label).OnChange(save)
		hint(desc)
	})
}

func (a *App) editorialScoringCard() {
	d := &a.desk
	b := &d.draft.Brief
	if b.Weights == nil {
		defaults := curation.DefaultScoreWeights()
		b.Weights = &defaults
	}
	cardSurface(14).Style(s.Padding(16, 18), s.Gap(12)).Children(func() {
		deskTitle(tr("3. Scoring focus"))
		hint(tr("Tune how much each dimension counts when this workspace ranks topics."))
		ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
			quietButton(tr("Follow trends")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { a.applyScorePreset(curation.TrendScoreWeights()) }))
			quietButton(tr("Prioritize quality")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { a.applyScorePreset(curation.QualityScoreWeights()) }))
			quietButton(tr("Balanced")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { a.applyScorePreset(curation.DefaultScoreWeights()) }))
		})
		weightSlider(tr("Heat"), tr("Engagement and propagation velocity"), &b.Weights.Heat)
		weightSlider(tr("Growth momentum"), tr("Measured counter growth across refreshes"), &b.Weights.Growth)
		weightSlider(tr("Content quality"), tr("AI quality score of the source material"), &b.Weights.Quality)
		weightSlider(tr("Freshness"), tr("How recently the story was first published"), &b.Weights.Freshness)
		weightSlider(tr("Multi-source validation"), tr("Independent sources and cross-platform spread"), &b.Weights.Sources)
		hint(tr("0 ignores a dimension, 1 keeps the default and 5 heavily prioritizes it."))
	})
}

func (a *App) editorialScopeCard() {
	d := &a.desk
	b := &d.draft.Brief
	cardSurface(14).Style(s.Padding(16, 18), s.Gap(10)).Children(func() {
		deskTitle(tr("2. Information scope"))
		hint(tr("Choose which subscription groups and time window this workspace monitors."))

		hint(tr("Subscription groups · select any, leave empty for all"))
		groups := slices.Clone(a.stats.SourceCategories)
		for _, g := range b.Groups {
			if !slices.Contains(groups, g) {
				groups = append(groups, g)
			}
		}
		if len(groups) == 0 {
			metaLabel(tr("No subscription groups yet — all subscriptions will be included."))
		} else {
			ui.Row().Style(s.Wrap(true), s.Gap(5)).Children(func() {
				for _, g := range groups {
					if g == "" {
						continue
					}
					g := g
					i := slices.Index(b.Groups, g)
					pill(categoryDisplay(g), i >= 0).OnClick(a.action(func() {
						if i >= 0 {
							b.Groups = slices.Delete(b.Groups, i, i+1)
						} else {
							b.Groups = append(b.Groups, g)
						}
					}))
				}
			})
		}

		ui.Field(tr("Publication window"), func() {
			labels := []string{tr("Any time"), tr("Past %dh", 6), tr("Past %dh", 24), tr("Past %dh", 72), tr("Past %dh", 168)}
			hours := []int{0, 6, 24, 72, 168}
			cur := labels[max(0, slices.Index(hours, b.Hours))]
			selectInput(&cur, labels).Style(s.MaxWidth(220)).OnChange(a.action(func() {
				if i := slices.Index(labels, cur); i >= 0 {
					b.Hours = hours[i]
				}
			}))
		})

		a.scopePreview()

		collapsibleInput(tr("Precision filters (keywords, benchmarks & specific sources)"), &d.scopeAdvanced, func() {
			ui.Field(tr("Include any keyword"), func() {
				textInput(&b.Include).Placeholder(tr("Comma-separated, e.g. Agent, AI video, Codex")).OnChange(a.action(func() {}))
			})
			ui.Field(tr("Exclude keywords"), func() {
				textInput(&b.Exclude).Placeholder(tr("Comma-separated")).OnChange(a.action(func() {}))
			})
			ui.Field(tr("Benchmark accounts"), func() {
				textInput(&b.Accounts).Placeholder(tr("Author or channel names, comma-separated · local matches +10"))
			})
			if len(d.creators) > 0 {
				hint(tr("Quick pick from captured creators (click to toggle):"))
				ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
					limit := min(len(d.creators), 24)
					for _, c := range d.creators[:limit] {
						cur := c
						selected := b.Matches(cur.Author)
						label := fmt.Sprintf("%s · %s (%d)", platformCardTitle(cur.Platform), cur.Author, cur.Posts)
						pill(label, selected).OnClick(a.action(func() {
							b.Accounts, _ = toggleAccountString(b.Accounts, cur.Author)
						}))
					}
				})
			}
			if len(d.allSources) > 0 {
				hint(tr("Specific subscriptions · optional direct picks (combined with groups)"))
				ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
					for _, src := range d.allSources {
						srcItem := src
						idx := slices.Index(b.SourceIDs, srcItem.ID)
						label := srcItem.Name
						if srcItem.Category != "" {
							label += " · " + srcItem.Category
						}
						pill(label, idx >= 0).OnClick(a.action(func() {
							if idx >= 0 {
								b.SourceIDs = slices.Delete(b.SourceIDs, idx, idx+1)
							} else {
								b.SourceIDs = append(b.SourceIDs, srcItem.ID)
							}
						}))
					}
				})
			}
			if len(d.feeds) > 0 || d.draft.Feed != "" {
				labels := []string{tr("Entire library")}
				cur := labels[0]
				if d.draft.Feed != "" {
					cur = tr("Missing channel")
				}
				for i, f := range d.feeds {
					label := fmt.Sprintf("%d · %s", i+1, f.Name)
					labels = append(labels, label)
					if f.ID == d.draft.Feed {
						cur = label
					}
				}
				ui.Field(tr("Material source"), func() {
					selectInput(&cur, labels).OnChange(a.action(func() {
						for i, l := range labels {
							if l == cur {
								d.draft.Feed = ""
								if i > 0 {
									d.draft.Feed = d.feeds[i-1].ID
								}
								return
							}
						}
					}))
				})
			}
		})
	})
}

func (a *App) editorialTargetsRow() {
	b := &a.desk.draft.Brief
	if b.Total() == 0 {
		b.Posts, b.Articles, b.Videos = 6, 1, 1
	}
	hint(tr("Output targets · up to 10 ideas in total"))
	ui.Row().Style(s.Gap(14), s.Wrap(true), s.Align(s.Center)).Children(func() {
		for i, p := range []*int{&b.Posts, &b.Articles, &b.Videos} {
			p := p
			v := float64(*p)
			deskRow(func() {
				hint([]string{tr("Short post"), tr("Full article"), tr("Video script")}[i])
				numberStepper(&v, 0, 10, 1, "", func() { *p = int(v) })
			})
		}
	})
}
