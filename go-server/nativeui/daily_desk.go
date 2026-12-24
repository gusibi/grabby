package nativeui

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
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

// picksFingerprint hashes every input SelectDailyPicks/coverage/pitch read.
// Recomputing picks for 480 topics on every render (including 1s activity
// updates) was one of the main UI-thread stalls; the fingerprint lets the
// cached result survive unrelated re-renders while still invalidating on any
// real change.
func (d *workspaceState) picksFingerprint() uint64 {
	h := fnv.New64a()
	var buf [8]byte
	num := func(n int64) {
		binary.LittleEndian.PutUint64(buf[:], uint64(n))
		_, _ = h.Write(buf[:])
	}
	str := func(s string) {
		num(int64(len(s)))
		_, _ = h.Write([]byte(s))
	}
	num(d.updated.UnixNano())
	if d.onlyIdeas {
		num(1)
	} else {
		num(0)
	}
	for _, t := range d.topics {
		str(t.status)
		str(t.primaryPlatform)
		num(int64(t.score))
		num(int64(t.rawQuality))
		if t.noise {
			num(1)
		} else {
			num(0)
		}
		num(int64(len(t.items)))
		for _, it := range t.items {
			num(it.ID)
			str(it.Title)
			str(it.URL)
			if it.PublishedAt != nil {
				num(it.PublishedAt.UnixNano())
			} else {
				num(-1)
			}
		}
	}
	for _, r := range d.results {
		str(r.Format)
		str(r.Title)
		num(r.Revision)
		num(r.Created.UnixNano())
		if r.Trashed {
			num(1)
		} else {
			num(0)
		}
		num(int64(len(r.Evidence)))
		for _, e := range r.Evidence {
			num(e.ID)
			str(e.Title)
			str(e.URL)
		}
		num(int64(len(r.Pitches)))
		for _, p := range r.Pitches {
			num(p.ItemID)
		}
	}
	return h.Sum64()
}

func (d *workspaceState) dailyPicks() []int {
	key := d.picksFingerprint()
	if d.picksValid && d.picksKey == key {
		return d.picksCache
	}
	var out []int
	if d.onlyIdeas {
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
	} else {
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
		out = curation.SelectDailyPicks(inputs, d.results, curation.DefaultDailyPickLimit)
	}
	d.picksKey = key
	d.picksValid = true
	d.picksCache = out
	return out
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
	if ind := t.independent(); ind > 1 {
		evidence = tr("%d independent sources · cross-check", ind)
	} else if t.sources > 1 {
		evidence = tr("%d sources · likely one origin · verify", t.sources)
	}
	if len(t.risingPlatforms) > 1 {
		evidence = tr("%d platforms growing", len(t.risingPlatforms)) + " · " + evidence
	} else if len(t.platforms) > 1 {
		evidence = tr("%d platforms mentioned", len(t.platforms)) + " · " + evidence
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
				if b.Matches(d.readMetrics(it).Author) {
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
func (a *App) firstRunHome(visible []int) {
	d := &a.desk
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(0, 0, 24, 0), s.MaxWidth(880)).Children(func() {
			cardSurface(14).Style(s.Padding(16, 18), s.Gap(8)).Children(func() {
				deskRow(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						deskTitle(tr("Your top topics worth doing today"))
						meta := d.scopeText()
						if p := d.active.Brief.Platform; p != "" {
							meta = tr("Default platform: %s", p) + " · " + meta
						}
						metaLabel(meta)
					})
					quietButton(tr("Browse all topics")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() { d.navigate("topics") }))
					quietButton(tr("Adjust scope")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
						d.prepareDraftConfig()
						d.navigate("config")
					}))
				})
				hint(tr("Each card shows why it is worth doing and its source evidence. Pick one and write, or browse all topics."))
			})
			for rank, idx := range visible[:min(3, len(visible))] {
				rank := rank
				t := d.topics[idx]
				firstID := t.items[0].ID
				cardSurface(12).Style(s.Padding(14, 16), s.Gap(8)).Children(func() {
					deskRow(func() {
						ui.Text(fmt.Sprintf("#%d", rank+1)).Style(s.FontSize(18), s.FontWeight(700), s.TextColor(orange()))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(orDefault(t.items[0].Title, t.items[0].URL)).Style(s.FontSize(15), s.FontWeight(650), s.MaxLines(2))
							ui.Text(d.dailyReason(t)).Style(s.FontSize(11.5), s.TextColor(textSoft()), s.MaxLines(2))
						})
						metaLabel(tr("%d pts · %d sources (%d independent)", t.score, t.sources, t.independent()))
					})
					ui.Text(d.why(t)).Style(s.FontSize(12.5), s.LineHeight(1.45), s.MaxLines(7))
					ui.Column().Style(s.Gap(2)).Children(func() {
						metaLabel(tr("Evidence"))
						for _, it := range t.items[:min(2, len(t.items))] {
							a.deskReference(it)
						}
						if len(t.items) > 2 {
							metaLabel(tr("+%d more sources", len(t.items)-2))
						}
					})
					deskRow(func() {
						plat := orDefault(orDefault(d.target, d.active.Brief.Platform), "X")
						format := "post"
						if plat == "公众号" {
							format = "article"
						}
						primaryButton(tr("Write this with AI"), d.taskBusy()).OnClick(a.action(func() { a.writeDesk(t, format) }))
						quietButton(tr("Open topic details")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
							d.navigate("topics")
							for i, index := range d.visible() {
								if len(d.topics[index].items) > 0 && d.topics[index].items[0].ID == firstID {
									d.selected = i
									break
								}
							}
							d.detail = true
						}))
					})
				})
			}
			if len(visible) < 3 {
				hint(tr("Fewer than 3 picks right now. Collect more sources or widen the time window in Adjust scope."))
			}
			deskRow(func() {
				quietButton(tr("Collect from sources")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(a.collectDesk))
			})
		})
	})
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
					if v.Draft == saved.Draft {
						v.SentenceRefs = saved.SentenceRefs
					}
					if publish && d.history && d.output == i {
						d.published = v.Link != ""
						d.archiveView = false
					}
				}
				if publish {
					if saved.Link != "" && edit.Feedback == nil {
						a.notify(tr("Publication saved · moved to Review"))
					} else if saved.Link == "" && edit.Feedback == nil {
						a.notify(tr("Link cleared · moved back to drafts"))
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
		} else if r.Format == "article" {
			countText += " · " + tr("X thread ≤130 per card")
			for _, card := range curation.SplitDraftCards(r.Title, r.Draft, r.Platform, r.Format) {
				if len([]rune(strings.TrimSpace(card.Body))) > 130 {
					overLimit = true
				}
			}
		}
	case "小红书":
		countText += " · " + tr("RedNote title ≤20 / body ≤900")
		overLimit = titleRunes > 20 || bodyRunes > 900
	case "公众号":
		countText += " · " + tr("WeChat target ~1200")
		overLimit = bodyRunes > 1400
	}
	issues := curation.CheckDraftQuality(r.Title, r.Draft, r.Platform, r.Format)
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
		if overLimit {
			quietButtonDisabled(tr("Fit platform limit"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(orange().Alpha(0.6)), s.FontSize(11.5), s.Padding(3, 8)).Tooltip(tr("Ask AI to compress the title and body to fit the platform's hard limits while keeping key facts.")).OnClick(a.action(func() {
				a.rewriteDeskDraft(r.ID, "fit", "", "")
			}))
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

	if len(issues) > 0 {
		ui.Row().Style(s.Wrap(true), s.Gap(6), s.Padding(6, 10), s.Radius(8), s.Background(warm()), s.Align(s.Center)).Children(func() {
			ui.Text("⚠ "+strings.Join(issues, " · ")).Style(s.FontSize(11.5), s.TextColor(orange()), s.Grow(1), s.MinWidth(0))
		})
	}
	if len(r.SentenceRefs) > 0 {
		unverified := 0
		for _, ref := range r.SentenceRefs {
			if ref.Unverified {
				unverified++
			}
		}
		ui.Column().Style(s.Padding(10, 12), s.Radius(10), s.Background(bgSubtle()), s.Gap(6)).Children(func() {
			deskRow(func() {
				ui.Text(tr("Sentence-level sources")).Style(s.FontSize(12.5), s.FontWeight(650), s.Grow(1))
				metaLabel(tr("%d sentences traced", len(r.SentenceRefs)))
				if unverified > 0 {
					ui.Text(tr("%d need verification", unverified)).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(orange()))
				}
			})
			for _, ref := range r.SentenceRefs {
				ref := ref
				ui.Column().Style(s.Padding(7, 9), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(4)).Children(func() {
					ui.Text(ref.Text).Style(s.FontSize(12.5), s.LineHeight(1.45))
					ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
						if ref.Unverified {
							ui.Text(tr("Needs verification")).Style(s.FontSize(11), s.FontWeight(650), s.TextColor(orange()), s.Padding(1, 6), s.Radius(5), s.Background(warm()))
						}
						for _, ev := range ref.Evidence {
							ev := ev
							label := orDefault(ev.Source, ev.Title)
							if label == "" {
								label = ev.URL
							}
							quietButton(truncate(label, 20)).Tooltip(ev.Title+" · "+ev.URL).Style(s.FontSize(11), s.Padding(1, 6)).OnClick(a.action(func() {
								if ev.URL != "" {
									if err := openExternal(ev.URL); err != nil {
										a.notifyErr(err.Error())
									}
								}
							}))
						}
						if ref.Note != "" {
							ui.Text(ref.Note).Style(s.FontSize(11), s.TextColor(textSoft()), s.MaxLines(2), s.Grow(1), s.MinWidth(0))
						}
					})
				})
			}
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
		quietButton(tr("Card studio / PNG")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11.5)).Tooltip(tr("Open the card studio inside the app to customize theme and export Retina PNG slides.")).OnClick(a.action(func() {
			if st.pending || st.saving {
				a.notifyErr(tr("Wait for drafts to save."))
				return
			}
			a.openCardStudio(d.active.ID, r.ID, r.Title)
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
		if r.PublishedAt != nil {
			if len(r.Records) == 0 {
				hint(tr("Link saved. Come back after 24 hours to record views/likes and review performance in Review."))
				ui.Column().Style(s.Gap(2)).Children(func() {
					quietButton(tr("Clear link (move back to drafts)")).Style(s.FontSize(11), s.Padding(2, 6)).Tooltip(tr("Remove the published link if you pasted the wrong URL or published elsewhere.")).OnClick(a.action(func() {
						if st.pending || st.saving {
							return
						}
						st.link = ""
						st.publish = true
						a.queueDraft(r.ID, true)
					}))
				})
			} else {
				hint(tr("Metrics recorded for this link. Update totals anytime; review the trend in Review."))
			}
		}
	})
}
