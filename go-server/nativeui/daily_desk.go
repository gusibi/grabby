package nativeui

import (
	"fmt"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
	"os"
	"sort"
	"strings"
	"time"
)

func (d *workspaceState) coverage(t deskTopic) (known bool, fresh int64) {
	var last time.Time
	var unseen []Item
	for _, it := range t.items {
		found := false
		for _, r := range d.results {
			if r.Trashed || !r.IsDraft() {
				continue
			}
			for _, e := range r.Evidence {
				if it.ID == e.ID || strings.TrimSpace(it.Title) != "" && strings.EqualFold(strings.TrimSpace(it.Title), strings.TrimSpace(r.Title)) || it.URL != "" && it.URL == e.URL || strings.TrimSpace(it.Title) != "" && strings.EqualFold(strings.TrimSpace(it.Title), strings.TrimSpace(e.Title)) {
					found = true
					known = true
					if r.Created.After(last) {
						last = r.Created
					}
				}
			}
		}
		if !found {
			unseen = append(unseen, it)
		}
	}
	if known {
		for _, it := range unseen {
			if it.PublishedAt != nil && !last.IsZero() && it.PublishedAt.After(last) {
				return true, it.ID
			}
		}
	}
	return known, 0
}
func (d *workspaceState) dailyPicks() []int {
	if d.onlyIdeas {
		var out []int
		scores := map[int]int{}
		for i, t := range d.topics {
			if t.status == "ignored" || t.status == "done" {
				continue
			}
			known, newID := d.coverage(t)
			if known && newID == 0 {
				continue
			}
			if d.pitch(t) == nil {
				continue
			}
			score := t.score
			if t.status == "adopted" {
				score += 30
			}
			scores[i] = score
			out = append(out, i)
		}
		sort.SliceStable(out, func(i, j int) bool { return scores[out[i]] > scores[out[j]] })
		return out
	}

	inputs := make([]curation.PickInput, 0, len(d.topics))
	for _, t := range d.topics {
		ids := make([]int64, 0, len(t.items))
		urls := make(map[int64]string, len(t.items))
		titles := make(map[int64]string, len(t.items))
		pubs := make(map[int64]*time.Time, len(t.items))
		for _, it := range t.items {
			ids = append(ids, it.ID)
			urls[it.ID] = it.URL
			titles[it.ID] = it.Title
			pubs[it.ID] = it.PublishedAt
		}
		inputs = append(inputs, curation.PickInput{
			Sample:     curation.TopicSample{IDs: ids, Score: t.score, PrimaryPlatform: t.primaryPlatform, RawQuality: t.rawQuality, Noise: t.noise},
			ItemURLs:   urls,
			Titles:     titles,
			PubTimes:   pubs,
			Status:     t.status,
			Platform:   t.primaryPlatform,
			RawQuality: t.rawQuality,
			Noise:      t.noise,
		})
	}
	return curation.SelectDailyPicks(inputs, d.results, curation.DefaultDailyPickLimit)
}
func (d *workspaceState) newTopic(t deskTopic) bool {
	return !t.estimated && !t.firstPublished.IsZero() && !t.firstPublished.After(d.updated) && t.firstPublished.After(d.updated.Add(-6*time.Hour))
}
func (d *workspaceState) dailyReason(t deskTopic) string {
	reason := tr("Worth a look recently")
	if t.accelerating {
		reason = tr("Accelerating")
	} else if t.rising() {
		reason = tr("Measured growth")
	} else if t.growing() {
		reason = tr("More reports")
	} else if t.rawQuality >= 8 {
		reason = tr("High quality (%d/10)", t.rawQuality)
	} else if t.awaitingSample {
		reason = tr("Insufficient samples (1 observation)")
	} else if d.newTopic(t) {
		reason = tr("Last six hours")
	}
	status := tr("No draft")
	if known, _ := d.coverage(t); known {
		status = tr("Follow-up candidate")
	} else if t.status == "adopted" {
		status = tr("To write")
	}
	evidence := tr("Single source · verify")
	if t.sourceScore > 5 {
		evidence = tr("%d sources · cross-check", t.sources)
	}
	if len(t.risingPlatforms) > 1 {
		evidence = tr("%d platforms growing", len(t.risingPlatforms))
	} else if len(t.platforms) > 1 {
		evidence = tr("%d platforms mentioned", len(t.platforms))
	}
	return strings.Join([]string{reason, status, evidence}, " · ")
}
func (a *App) dailyHeader() {
	d := &a.desk
	deskRow(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			deskTitle(tr("Today’s picks · %d", len(d.dailyPicks())))
			metaLabel(d.scopeText() + " · " + tr("Local shortlist. AI uses up to 20 excerpts and recent draft titles."))
		})
		a.dailyDateSwitcher()
		pill(tr("Ranking rules"), d.showRules).Tooltip(tr("See how Grabby scores and selects Today’s picks.")).OnClick(a.action(func() {
			d.showRules = !d.showRules
		}))
		if d.historyDay == "" {
			quietButtonDisabled(tr("Generate ideas"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr("Use AI to suggest writing angles and opening hooks for top unwritten topics.")).OnClick(a.action(a.makeIdeas))
		}
	})
	if d.showRules {
		cardSurface(12).Style(s.Padding(12, 14), s.Gap(6), s.Background(bgSubtle())).Children(func() {
			deskRow(func() {
				ui.Text(tr("How Today’s picks are selected (0 Token local scoring)")).Style(s.FontSize(13), s.FontWeight(650), s.Grow(1))
				quietButton(tr("Dismiss")).Style(s.FontSize(11)).OnClick(a.action(func() { d.showRules = false }))
			})
			hint(tr("1. Eligibility: Excludes ignored, done, and already-drafted topics (unless a newer report arrived after your draft). Adopted topics get +30 priority, then the Top 5 enter Today’s picks."))
			hint(tr("2. Score breakdown: Independent voices/sources (4 for 1, +9 each additional, max 40) + Spread velocity (counter per hour since publication, 0–30) + Platform heat (0–12) + 1h/6h Growth momentum (0–50) + Cross-platform resonance (0–28) + Freshness (0–36, halves every 12h) + Benchmark account (+12) + AI Quality tiebreaker (0–4)."))
			hint(tr("3. Why single-source posts appear: If many people discuss the same launch using different titles or languages, run “AI cluster” in Setup → Operations & logs to merge them into one multi-source hotspot; growth momentum activates after 2+ fetches of the same post."))
		})
	}
}
func (a *App) unmatchedBenchmarks() {
	d := &a.desk
	var missing []string
	for _, name := range item.Terms(d.active.Brief.Accounts) {
		b := curation.Brief{Accounts: name}
		found := false
		for _, t := range d.topics {
			for _, it := range t.items {
				if b.Matches(curation.ReadMetrics(it.Metadata, it.URL).Author) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		metaLabel(tr("No matching author in this selection · %s", strings.Join(missing, ", ")))
	}
}
func (d *workspaceState) resultList() []int {
	var out []int
	for i, r := range d.results {
		if d.trash != r.Trashed {
			continue
		}
		if d.archiveView {
			if r.IsDraft() {
				continue
			}
		} else if !r.IsDraft() || d.published != (r.Link != "") {
			continue
		}
		out = append(out, i)
	}
	return out
}

type draftSave struct {
	counters                [4]string
	feedback                *curation.Metrics
	timer                   *time.Timer
	pending, saving, failed bool
	conflict                bool
	err                     string
	link                    string
	rewrite                 string
	publish                 bool
}

func (d *workspaceState) savingDrafts() bool {
	for _, n := range d.notes {
		if n.dirty || n.failed || n.saving {
			return true
		}
	}
	for _, v := range d.saves {
		if v.pending || v.saving || v.failed {
			return true
		}
	}
	return false
}
func (a *App) queueDraft(id int64, immediate bool) {
	d := &a.desk
	st := d.saves[id]
	st.pending = true
	if st.timer != nil {
		st.timer.Stop()
	}
	if immediate {
		a.flushDraft(id, st)
		return
	}
	st.timer = time.AfterFunc(450*time.Millisecond, func() { a.post(func() { a.flushDraft(id, st) }) })
}
func (a *App) flushDraft(id int64, st *draftSave) {
	d := &a.desk
	if d.saves[id] != st || st.saving || !st.pending {
		return
	}
	for _, r := range d.results {
		if r.ID != id {
			continue
		}
		st.pending = false
		st.saving = true
		st.failed = false
		st.conflict = false
		st.err = ""
		edit := curation.DraftEdit{ID: id, Revision: r.Revision, Title: r.Title, Draft: r.Draft, Link: r.Link}
		edit.Feedback = st.feedback
		publish := st.publish
		st.publish = false
		if publish {
			edit.Link = st.link
		}
		path := fmt.Sprintf("/api/workspaces/%d/edit", d.active.ID)
		go func() {
			var saved curation.Result
			err := a.client.post(path, edit, &saved)
			a.post(func() {
				st.saving = false
				if err != nil {
					st.failed = true
					st.err = err.Error()
					if publish {
						// Preserve publish intent so retrying with a corrected link succeeds.
						st.publish = true
					}
					if strings.Contains(st.err, "已更新") || strings.Contains(st.err, "409") {
						st.conflict = true
					}
					a.notifyErr(err.Error())
					return
				}
				for i := range d.results {
					v := &d.results[i]
					if v.ID != id {
						continue
					}
					if edit.Feedback != nil {
						st.feedback = nil
						st.counters = [4]string{}
					}
					if v.Link != saved.Link {
						v.Captured = nil
					}
					v.Records = saved.Records
					v.Revision = saved.Revision
					v.Link = saved.Link
					v.PublishedAt = saved.PublishedAt
					if publish && d.history && d.output == i {
						d.published = v.Link != ""
						d.archiveView = false
					}
				}
				if st.pending {
					a.flushDraft(id, st)
				}
			})
		}()
		return
	}
}
func (d *workspaceState) draftDoc(r *curation.Result) *richtext.Document {
	if d.docs == nil {
		d.docs = map[int64]*richtext.Document{}
	}
	doc := d.docs[r.ID]
	if doc == nil {
		doc = richtext.NewDocument(richtext.ParseMarkdown(r.Draft))
		d.docs[r.ID] = doc
	}
	return doc
}

func (a *App) draftEditor(r *curation.Result) {
	d := &a.desk
	if d.saves == nil {
		d.saves = map[int64]*draftSave{}
	}
	if d.saves[r.ID] == nil {
		d.saves[r.ID] = &draftSave{link: r.Link}
	}
	st := d.saves[r.ID]
	doc := d.draftDoc(r)
	if r.PublishedAt != nil {
		a.publicationStats(r, st)
	}
	changed := a.action(func() { a.queueDraft(r.ID, false) })
	titleRunes := len([]rune(strings.TrimSpace(r.Title)))
	bodyRunes := len([]rune(strings.TrimSpace(r.Draft)))
	countText := tr("Title %d chars · Body %d chars", titleRunes, bodyRunes)
	overLimit := false
	switch r.Platform {
	case "X":
		if r.Format == "post" {
			countText += " · " + tr("X limit 140")
			overLimit = bodyRunes > 140
		}
	case "小红书":
		countText += " · " + tr("RedNote title ≤20 / body ≤900")
		overLimit = titleRunes > 20 || bodyRunes > 900
	case "公众号":
		countText += " · " + tr("WeChat target ~1200")
	}
	deskRow(func() {
		if overLimit {
			ui.Text(countText).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.FontWeight(600), s.Grow(1))
		} else {
			ui.Text(countText).Style(s.FontSize(12), s.TextColor(textSoft()), s.Grow(1))
		}
		if st.failed {
			quietButton(tr("Retry save")).OnClick(a.action(func() { a.queueDraft(r.ID, true) }))
			if st.conflict {
				quietButton(tr("Load latest")).Tooltip(tr("Fetch the latest server revision so you can retry saving or save a copy.")).OnClick(a.action(func() { a.syncDraftLatestRevision(r.ID) }))
			}
			quietButton(tr("Save as copy")).Tooltip(tr("Create a new draft copy with your current local text so nothing is lost.")).OnClick(a.action(func() {
				st.failed = false
				st.pending = false
				st.publish = false
				a.createManualTopicDraft(orDefault(r.Title, tr("Draft title"))+tr(" (Copy)"), r.TopicID, r.Draft, r.Evidence)
			}))
			quietButton(tr("Discard unsaved")).Tooltip(tr("Clear the failed save state so you can switch workspaces safely.")).OnClick(a.action(func() {
				st.failed = false
				st.pending = false
				st.publish = false
				st.conflict = false
				st.err = ""
			}))
		} else if st.pending || st.saving {
			metaLabel(tr("Saving…"))
		} else {
			metaLabel(tr("Saved locally"))
		}
	})
	if st.failed && st.err != "" {
		ui.Text(tr("Save failed (local text preserved — copy, export, or save as copy): %s", st.err)).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
	}
	textInput(&r.Title).Placeholder(tr("Draft title")).OnChange(changed)
	if len(r.TitleOptions) > 0 {
		ui.Row().Style(s.Wrap(true), s.Gap(5), s.Align(s.Center)).Children(func() {
			metaLabel(tr("Title ideas:"))
			for _, opt := range r.TitleOptions {
				opt := opt
				active := strings.TrimSpace(r.Title) == strings.TrimSpace(opt)
				btn := ui.ButtonBase().Style(s.Padding(3, 8), s.Radius(6), s.FontSize(11.5), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover)))
				if active {
					btn.Style(s.Background(warm()), s.BorderColor(orange().Alpha(0.5)))
				}
				btn.Children(func() {
					ui.Text(truncate(opt, 36)).Style(s.MaxLines(1))
				}).OnClick(a.action(func() {
					if r.Title != opt {
						r.Title = opt
						a.queueDraft(r.ID, false)
					}
				}))
			}
		})
	}

	if issues := curation.CheckDraftQuality(r.Title, r.Draft, r.Platform, r.Format); len(issues) > 0 {
		ui.Row().Style(s.Wrap(true), s.Gap(6), s.Padding(6, 10), s.Radius(8), s.Background(warm()), s.Align(s.Center)).Children(func() {
			ui.Text("⚠ "+strings.Join(issues, " · ")).Style(s.FontSize(11.5), s.TextColor(orange()), s.Grow(1), s.MinWidth(0))
		})
	}

	cards := d.cardsFor(r)
	ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
		if r.TemplateName != "" {
			softChip(tr("Template: %s", r.TemplateName))
		}
		pill(tr("Full text"), !d.cardMode).OnClick(a.action(func() { d.cardMode = false }))
		pill(tr("Cards (%d)", len(cards)), d.cardMode).OnClick(a.action(func() {
			if d.cards != nil {
				delete(d.cards, r.ID)
			}
			d.cardMode = true
		}))
		ui.Spacer().Style(s.Grow(1))
		quietButton(tr("Card studio / PNG")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11.5)).Tooltip(tr("Open the local card studio in your browser to customize theme and export Retina PNG slides.")).OnClick(a.action(func() {
			if st.pending || st.saving {
				a.notifyErr(tr("Wait for drafts to save."))
				return
			}
			url := fmt.Sprintf("%s/api/workspaces/%d/drafts/%d/cards", a.client.base, d.active.ID, r.ID)
			if err := openExternal(url); err != nil {
				a.notifyErr(err.Error())
			}
		}))
	})

	if d.cardMode {
		plat := orDefault(r.Platform, "X")
		isThread := plat == "X" && r.Format == "article"
		syncCards := func(next []curation.DraftCard) {
			d.cards[r.ID] = next
			r.Draft = curation.JoinDraftCards(next, plat, r.Format)
			if d.docs != nil {
				delete(d.docs, r.ID)
			}
			a.queueDraft(r.ID, false)
		}
		ui.Column().Style(s.Gap(8)).Children(func() {
			for idx := range cards {
				i := idx
				card := &cards[i]
				nChars := len([]rune(strings.TrimSpace(card.Body)))
				cardOver := isThread && nChars > 130
				label := fmt.Sprintf("P%d", i+1)
				if isThread {
					label = fmt.Sprintf("%d/%d", i+1, len(cards))
				}
				ui.Column().Style(s.Padding(10, 12), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						softChip(label)
						cntColor := textSoft()
						if cardOver {
							cntColor = s.Palette.Danger
						}
						ui.Text(fmt.Sprintf("%d 字", nChars)).Style(s.FontSize(11.5), s.TextColor(cntColor))
						ui.Spacer().Style(s.Grow(1))
						quietButton("↑").Disabled(i == 0).Style(s.FontSize(11), s.Padding(2, 6)).OnClick(a.action(func() {
							next := append([]curation.DraftCard(nil), cards...)
							next[i-1], next[i] = next[i], next[i-1]
							syncCards(next)
						}))
						quietButton("↓").Disabled(i == len(cards)-1).Style(s.FontSize(11), s.Padding(2, 6)).OnClick(a.action(func() {
							next := append([]curation.DraftCard(nil), cards...)
							next[i+1], next[i] = next[i], next[i+1]
							syncCards(next)
						}))
						quietButtonDisabled(tr("Rewrite card"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11), s.Padding(2, 7)).OnClick(a.action(func() {
							a.rewriteDeskCard(r.ID, i, st.rewrite)
						}))
						quietButton("×").Disabled(len(cards) <= 1).Style(s.FontSize(11), s.Padding(2, 6)).OnClick(a.action(func() {
							next := append([]curation.DraftCard(nil), cards[:i]...)
							next = append(next, cards[i+1:]...)
							syncCards(next)
						}))
					})
					if !isThread {
						textInput(&card.Heading).Placeholder(tr("Card heading (optional)")).OnChange(a.action(func() {
							syncCards(cards)
						}))
					}
					textArea(&card.Body).Placeholder(tr("Card body…")).Style(s.Height(92)).OnChange(a.action(func() {
						syncCards(cards)
					}))
				})
			}
			quietButton(tr("+ Add card")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(12)).OnClick(a.action(func() {
				next := append([]curation.DraftCard(nil), cards...)
				next = append(next, curation.DraftCard{})
				syncCards(next)
			}))
		})
	} else {
		// Rich-text Markdown editor with compact formatting toolbar
		ui.Column().Style(s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface), s.Overflow(s.Clip)).Children(func() {
			ui.Row().Style(s.Padding(5, 8), s.Gap(2), s.Align(s.Center), s.Background(bgSubtle()), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Wrap(true)).Children(func() {
				fmtBtn := func(label, tip string, fn func()) {
					ui.ButtonBase().Label(tip).Tooltip(tip).Style(s.Padding(3, 7), s.Radius(6), s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
						ui.Text(label)
					}).OnClick(a.action(func() {
						fn()
						r.Draft = doc.Text().Markdown()
						a.queueDraft(r.ID, false)
					}))
				}
				fmtBtn("H2", tr("Heading"), func() { doc.SetHeading(2) })
				fmtBtn("B", tr("Bold"), doc.ToggleBold)
				fmtBtn("I", tr("Italic"), doc.ToggleItalic)
				fmtBtn("•", tr("Bullet list"), func() { doc.ToggleList(richtext.Bullets) })
				fmtBtn("“", tr("Quote"), doc.ToggleQuote)
				fmtBtn("</>", tr("Inline code"), doc.ToggleCode)
				ui.Spacer().Style(s.Grow(1))
				fmtBtn("↩", tr("Undo"), doc.Undo)
				fmtBtn("↪", tr("Redo"), doc.Redo)
			})
			richtext.Editor(doc, richtext.EditorOptions{
				Label:       tr("Draft body"),
				Placeholder: tr("Write in Markdown or rich text… (# heading, **bold**, - list)"),
				FontSize:    14,
				LineHeight:  1.6,
				OnChange: a.action(func() {
					r.Draft = doc.Text().Markdown()
					a.queueDraft(r.ID, false)
				}),
			}).Style(s.Height(400), s.Padding(10, 12))
		})
	}
	if r.PublishedAt == nil && !a.desk.active.Archived {
		ui.Column().Style(s.Padding(10, 12), s.Radius(10), s.Background(bgSubtle()), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(5), s.Align(s.Center)).Children(func() {
				metaLabel(tr("AI rewrite"))
				rwBtn := func(label, instr, plat, fmtName string) {
					quietButtonDisabled(label, d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11.5), s.Padding(3, 8)).OnClick(a.action(func() {
						a.rewriteDeskDraft(r.ID, instr, plat, fmtName)
					}))
				}
				rwBtn(tr("More natural"), "humanize", "", "")
				rwBtn(tr("New hook"), "hook", "", "")
				rwBtn(tr("Shorter"), "shorter", "", "")
				rwBtn("→ X", "to_x", "X", "post")
				rwBtn(tr("→ X thread"), "to_x_thread", "X", "article")
				rwBtn("→ 小红书", "to_xhs", "小红书", "post")
				rwBtn("→ 公众号", "to_wechat", "公众号", "article")
			})
			deskRow(func() {
				textInput(&st.rewrite).Placeholder(tr("Tell AI how to revise (e.g. expand point 3, sound more casual)")).Style(s.Grow(1), s.MinWidth(0))
				quietButtonDisabled(tr("Rewrite"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(12)).OnClick(a.action(func() {
					a.rewriteDeskDraft(r.ID, st.rewrite, "", "")
				}))
			})
		})
	}
	deskRow(func() {
		quietButton(tr("Copy text")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { a.copyText(r.Draft) }))
		quietButton(tr("Export Markdown")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: tr("Export Markdown"), DefaultPath: fmt.Sprintf("grabby-%d.md", r.ID), Filters: []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}}})
			if err != nil || path == "" {
				return
			}
			if err = os.WriteFile(path, []byte("# "+r.Title+"\n\n"+r.Draft+"\n"), 0600); err != nil {
				a.notifyErr(err.Error())
				return
			}
			a.notify(tr("Exported to %s", path))
		}))
	})
	ui.Column().Style(s.Padding(12), s.Radius(10), s.Background(bgSubtle()), s.Gap(8)).Children(func() {
		if r.PublishedAt == nil {
			ui.Text(tr("Publish & track")).Style(s.FontSize(12.5), s.FontWeight(650))
			hint(tr("Paste the published URL to move this post into Review. Supports manual metric entry; auto-syncs if your account is subscribed."))
		} else {
			ui.Text(tr("Published link")).Style(s.FontSize(12.5), s.FontWeight(650))
		}
		deskRow(func() {
			textInput(&st.link).Placeholder(tr("Published URL · https://…")).Style(s.Grow(1), s.MinWidth(0))
			btnLabel := tr("Record publication")
			if r.PublishedAt != nil {
				btnLabel = tr("Update link")
			}
			primaryButton(btnLabel, false).OnClick(a.action(func() {
				if strings.TrimSpace(st.link) == "" {
					a.notifyErr(tr("Enter a publication URL."))
					return
				}
				st.publish = true
				a.queueDraft(r.ID, true)
			}))
		})
	})
}
