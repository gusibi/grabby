package nativeui

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

func (t deskTopic) rising() bool {
	for _, h := range []int{1, 6} {
		for _, r := range t.growth {
			if r.Hours == h {
				return r.Delta > 0
			}
		}
	}
	return false
}
func growthDetails(t deskTopic) {
	if len(t.growth) == 0 {
		if t.awaitingSample {
			hint(tr("Waiting for another sample · collect the same post again after about an hour"))
		} else {
			metaLabel(tr("No recent comparable samples"))
		}
		return
	}
	for _, it := range t.items {
		if it.ID == t.growth[0].ItemID {
			metaLabel(tr("Growth · %s · +%d pts", it.DisplaySource(), t.momentum))
			break
		}
	}
	for _, r := range t.growth {
		label := map[string]string{"views": tr("Views gained"), "score": tr("Score gained"), "saves": tr("Saves gained")}[r.Metric]
		hint(fmt.Sprintf("%s +%d  ·  %.1f h  ·  %.1f/h", label, r.Delta, r.Elapsed, float64(r.Delta)/r.Elapsed))
	}
}
func (a *App) publicationStats(r *curation.Result, st *draftSave) {
	ui.Column().Style(s.Padding(12, 14), s.Radius(12), s.Background(bgSubtle()), s.Gap(10)).Children(func() {
		deskRow(func() {
			ui.Text(tr("Post performance")).Style(s.FontSize(13.5), s.FontWeight(650), s.Grow(1))
			if r.PublishedAt != nil {
				metaLabel(tr("Recorded %s", r.PublishedAt.Local().Format("2006-01-02 15:04")))
			}
		})
		if len(r.Records) > 0 {
			m := r.Records[0].Metrics
			var prev *curation.Metrics
			if len(r.Records) > 1 {
				p := r.Records[1].Metrics
				prev = &p
			}
			metricCard := func(label string, val int, delta int, hasDelta bool) {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(8, 10), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(2)).Children(func() {
					metaLabel(label)
					ui.Text(formatCount(val)).Style(s.FontSize(18), s.FontWeight(700), s.MaxLines(1))
					if hasDelta {
						col := textSoft()
						if delta > 0 {
							col = s.Palette.Success
						}
						ui.Text(fmt.Sprintf("%+d", delta)).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(col))
					}
				})
			}
			ui.Row().Style(s.Gap(6)).Children(func() {
				hasPrev := prev != nil
				dv, dl, ds, dr := 0, 0, 0, 0
				if hasPrev {
					dv = m.Views - prev.Views
					dl = m.Likes - prev.Likes
					ds = m.Saves - prev.Saves
					dr = m.Replies - prev.Replies
				}
				metricCard(tr("Total views"), m.Views, dv, hasPrev)
				metricCard(tr("Total likes"), m.Likes, dl, hasPrev)
				metricCard(tr("Total saves"), m.Saves, ds, hasPrev)
				metricCard(tr("Total replies"), m.Replies, dr, hasPrev)
			})
			if len(r.Records) >= 2 {
				a.performanceChart(r.Records)
			}
		}
		if len(r.Captured) > 0 {
			for _, sample := range r.Captured[:min(3, len(r.Captured))] {
				metaLabel(tr("Collected") + " · " + sample.At.Local().Format("01-02 15:04") + " · " + orDefault(metricText(sample.Metrics), "—"))
			}
		} else if len(r.Records) == 0 {
			hint(tr("No local samples for this exact link."))
		}
		ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
			for i, label := range []string{tr("Total views"), tr("Total likes"), tr("Total saves"), tr("Total replies")} {
				textInput(&st.counters[i]).Placeholder(label).Style(s.Width(86))
			}
			quietButton(tr("Record totals")).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
				if st.pending || st.saving {
					return
				}
				var m curation.Metrics
				for i, dest := range []*int{&m.Views, &m.Likes, &m.Saves, &m.Replies} {
					n, err := strconv.Atoi(strings.TrimSpace(st.counters[i]))
					if err != nil || n < 0 || n > 1000000000000 {
						a.notifyErr(tr("Enter four nonnegative totals."))
						return
					}
					*dest = n
				}
				st.feedback = &m
				a.queueDraft(r.ID, true)
			}))
		})
		for i, o := range r.Records {
			m := o.Metrics
			metaLabel(tr("Manual · %s · %d views · %d likes · %d saves · %d replies", o.At.Local().Format("01-02 15:04"), m.Views, m.Likes, m.Saves, m.Replies))
			if i == 0 && len(r.Records) > 1 {
				last := r.Records[1].Metrics
				metaLabel(tr("Change · views %+d · likes %+d · saves %+d · replies %+d", m.Views-last.Views, m.Likes-last.Likes, m.Saves-last.Saves, m.Replies-last.Replies))
			}
			if i >= 4 {
				break
			}
		}
	})
}

func (a *App) performanceChart(records []curation.Observation) {
	// Records are newest-first; reverse for chronological left-to-right plotting.
	n := min(len(records), 12)
	labels := make([]string, n)
	vals := make([]float64, n)
	maxVal := 1.0
	for i := 0; i < n; i++ {
		rec := records[n-1-i]
		labels[i] = rec.At.Local().Format("01-02 15:04")
		vals[i] = float64(rec.Metrics.Views)
		if vals[i] > maxVal {
			maxVal = vals[i]
		}
	}
	x := chart.NewBand(labels...).Padding(0.15, 0.08)
	y := chart.NewLinear(0, maxVal).Nice(3)
	xs := make([]float32, n)
	ys := make([]float32, n)
	lo := make([]float32, n)
	for i := 0; i < n; i++ {
		xs[i] = x.Band(i).Mid()
		ys[i] = y.At(vals[i])
		lo[i] = 0
	}
	accent := s.Palette.Accent
	ui.Column().Style(s.Padding(12, 14), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(12)).Children(func() {
		metaLabel(tr("Views trend"))
		chart.Plot(chart.Axes{Left: y.Ticks(3), Bottom: x.Ticks(), Gap: 6}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				p.FillPath(chart.Area(r, xs, lo, ys, chart.CurveLinear), accent.Alpha(0.14))
				p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2, accent)
			})
			for i := 0; i < n; i++ {
				chart.Point(xs[i], ys[i], 6, 6).Style(s.Radius(3), s.Background(accent))
			}
		}).Style(s.Height(118))
	})
}

func readSample(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return "", fmt.Errorf("invalid sample")
	}
	data, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil || !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return "", fmt.Errorf("invalid text")
	}
	text := []rune(strings.TrimSpace(string(data)))
	if len(text) == 0 {
		return "", fmt.Errorf("empty sample")
	}
	return string(text[:min(1200, len(text))]), nil
}
func (a *App) styleSamples() {
	b := &a.desk.draft.Brief
	hint(tr("Up to 5 TXT or Markdown samples. The first 1,200 characters of each are saved and sent to AI when drafting."))
	deskRow(func() {
		quietButton(tr("Import writing samples (%d/5)", len(b.Samples))).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Multiple: true, Title: tr("Writing samples"), Filters: []mygo.FileFilter{{Name: "Text", Extensions: []string{"txt", "md", "markdown"}}}})
			if err != nil || len(paths) == 0 {
				return
			}
			if len(paths)+len(b.Samples) > 5 {
				a.notifyErr(tr("Five samples maximum."))
				return
			}
			var add []string
			for _, path := range paths {
				sample, err := readSample(path)
				if err != nil {
					a.notifyErr(tr("Select UTF-8 text files up to 2 MB."))
					return
				}
				add = append(add, sample)
			}
			b.Samples = append(b.Samples, add...)
		}))
	})
	for i, sample := range b.Samples {
		i := i
		deskRow(func() {
			ui.Text(sample).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(12))
			quietButton(tr("Remove sample")).OnClick(a.action(func() { b.Samples = append(append([]string{}, b.Samples[:i]...), b.Samples[i+1:]...) }))
		})
	}
}

func toggleAccountString(accounts, author string) (string, bool) {
	target := strings.TrimPrefix(strings.TrimSpace(author), "@")
	if target == "" {
		return accounts, false
	}
	var kept []string
	removed := false
	for _, term := range item.Terms(accounts) {
		clean := strings.TrimPrefix(strings.TrimSpace(term), "@")
		if strings.EqualFold(clean, target) {
			removed = true
			continue
		}
		kept = append(kept, term)
	}
	if !removed {
		kept = append(kept, target)
	}
	return strings.Join(kept, ", "), !removed
}

func (a *App) toggleBenchmarkAccount(author string) {
	d := &a.desk
	if d.busy || d.active.ID == 0 || d.active.Archived {
		return
	}
	next, added := toggleAccountString(d.active.Brief.Accounts, author)
	w := d.active
	w.Brief.Accounts = next
	d.active.Brief.Accounts = next
	d.draft.Brief.Accounts = next
	for i := range d.creators {
		if strings.EqualFold(strings.TrimPrefix(d.creators[i].Author, "@"), strings.TrimPrefix(strings.TrimSpace(author), "@")) {
			d.creators[i].Benchmark = added
		}
	}
	d.busy = true
	seq := d.seq
	go func() {
		var saved curation.Workspace
		err := a.client.post("/api/workspaces", w, &saved)
		a.post(func() {
			if seq != d.seq {
				return
			}
			d.busy = false
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			if added {
				a.notify(tr("Added %s to benchmark accounts", author))
			} else {
				a.notify(tr("Removed %s from benchmark accounts", author))
			}
			a.loadDesk(saved.ID)
		})
	}()
}

func (a *App) draftBenchmarkItem(it Item) {
	d := &a.desk
	if d.active.ID == 0 {
		return
	}
	a.submitDesk(curation.Generation{
		Platform:    orDefault(orDefault(d.target, d.active.Brief.Platform), "X"),
		Tone:        d.tone,
		TemplateID:  d.templateID,
		WorkspaceID: d.active.ID,
		Format:      "post",
		ItemIDs:     []int64{it.ID},
	})
}

func creatorMetricText(c curation.CreatorSummary) string {
	if c.PeakMetric <= 0 {
		return "—"
	}
	switch c.MetricUnit {
	case "saves":
		return tr("%s saves", formatCount(c.PeakMetric))
	case "likes":
		return tr("%s likes", formatCount(c.PeakMetric))
	case "score":
		return tr("%s points", formatCount(c.PeakMetric))
	default:
		return tr("%s views", formatCount(c.PeakMetric))
	}
}

func (a *App) benchmarkWeek() {
	d := &a.desk
	accounts := item.Terms(d.active.Brief.Accounts)
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.PaddingBottom(20)).Children(func() {
			if len(accounts) > 0 {
				hint(tr("Last 7 days · matching sources and keywords · up to 200 posts"))
				for _, name := range accounts {
					accName := name
					match := curation.Brief{Accounts: accName}
					var fresh, covered []Item
					for _, it := range d.benchmarks {
						if !match.Matches(curation.ReadMetrics(it.Metadata, it.URL).Author) {
							continue
						}
						if known, _ := d.coverage(deskTopic{items: []Item{it}}); known {
							covered = append(covered, it)
						} else {
							fresh = append(fresh, it)
						}
					}
					cardSurface(12).Style(s.Padding(14), s.Gap(8)).Children(func() {
						deskRow(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
								deskTitle(tr("%s · %d posts · %d without drafts", accName, len(fresh)+len(covered), len(fresh)))
							})
							quietButton(tr("Unfollow benchmark")).Disabled(d.busy).OnClick(a.action(func() {
								a.toggleBenchmarkAccount(accName)
							}))
						})
						if len(fresh)+len(covered) == 0 {
							hint(tr("No matches. Check subscriptions and author names."))
						}
						for _, it := range append(fresh, covered...) {
							curItem := it
							if len(covered) > 0 && curItem.ID == covered[0].ID {
								softChip(tr("Already covered"))
							}
							deskRow(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									a.deskReference(curItem)
									m := curation.ReadMetrics(curItem.Metadata, curItem.URL)
									metaLabel(a.itemSourceLabel(curItem, m) + " · " + curItem.FetchedAt.Local().Format("01-02 15:04") + "  " + metricText(m))
								})
								quietButtonDisabled(tr("Save as template"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(11.5)).OnClick(a.action(func() {
									a.extractTemplateFromItem(curItem.ID, "", "")
								}))
								quietButtonDisabled(tr("Draft angle"), d.taskBusy()).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).OnClick(a.action(func() {
									a.draftBenchmarkItem(curItem)
								}))
							})
						}
					})
				}
			}

			a.creatorDirectory()
		})
	})
}

func (a *App) creatorDirectory() {
	d := &a.desk
	cardSurface(12).Style(s.Padding(14), s.Gap(10)).Children(func() {
		deskRow(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				deskTitle(tr("Captured creators by platform · %d", len(d.creators)))
				hint(tr("Aggregated from this workspace’s sources over the last 30 days. Track any creator as a benchmark (+10 score & 7-day comparison)."))
			})
		})
		if len(d.creators) == 0 {
			hint(tr("No author metadata captured yet. Bind X, YouTube, Xiaohongshu, Reddit or TikTok sources and collect to see creators here."))
			return
		}
		counts := map[string]int{}
		for _, c := range d.creators {
			counts[c.Platform]++
		}
		ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
			pill(fmt.Sprintf("%s (%d)", tr("All"), len(d.creators)), d.creatorPlatform == "").OnClick(a.action(func() {
				d.creatorPlatform = ""
			}))
			for _, p := range []string{"X", "YouTube", "小红书", "Reddit", "TikTok", "抖音", "Web"} {
				if counts[p] == 0 {
					continue
				}
				plat := p
				pill(fmt.Sprintf("%s (%d)", platformCardTitle(plat), counts[plat]), d.creatorPlatform == plat).OnClick(a.action(func() {
					d.creatorPlatform = plat
				}))
			}
		})

		filtered := make([]curation.CreatorSummary, 0, len(d.creators))
		for _, c := range d.creators {
			if d.creatorPlatform == "" || c.Platform == d.creatorPlatform {
				filtered = append(filtered, c)
			}
		}
		if d.creatorSort == nil {
			d.creatorSort = ui.NewSignal(ui.SortOrder{})
		}
		order := d.creatorSort.Get()
		if order.Column != "" {
			slices.SortStableFunc(filtered, func(x, y curation.CreatorSummary) int {
				var cmp int
				switch order.Column {
				case "author":
					cmp = strings.Compare(strings.ToLower(x.Author), strings.ToLower(y.Author))
				case "platform":
					cmp = strings.Compare(platformCardTitle(x.Platform), platformCardTitle(y.Platform))
				case "posts":
					cmp = x.Posts - y.Posts
				case "peak":
					cmp = x.PeakMetric - y.PeakMetric
				case "latest":
					var xt, yt int64
					if x.LatestAt != nil {
						xt = x.LatestAt.Unix()
					}
					if y.LatestAt != nil {
						yt = y.LatestAt.Unix()
					}
					if xt < yt {
						cmp = -1
					} else if xt > yt {
						cmp = 1
					}
				}
				if order.Descending {
					return -cmp
				}
				return cmp
			})
		}

		cols := []ui.TableColumn{
			{ID: "author", Title: tr("Creator / channel"), MinWidth: 160, Sortable: true},
			{ID: "platform", Title: tr("Platform"), Width: 96, Sortable: true},
			{ID: "posts", Title: tr("Posts (30d)"), Width: 86, Align: s.End, Sortable: true},
			{ID: "peak", Title: tr("Peak engagement"), Width: 118, Align: s.End, Sortable: true},
			{ID: "latest", Title: tr("Last active"), Width: 100, Sortable: true},
			{ID: "action", Title: "", Width: 106, Align: s.End, Fixed: true},
		}
		tableH := float32(min(len(filtered), 12)*36 + 38)
		ui.Table(filtered, func(c curation.CreatorSummary) string { return c.Platform + ":" + c.Author }, cols, func(cur curation.CreatorSummary, col int) {
			switch col {
			case 0:
				ui.Text(cur.Author).Style(s.FontSize(12.5), s.FontWeight(550), s.MaxLines(1))
			case 1:
				softChip(platformCardTitle(cur.Platform))
			case 2:
				ui.Text(fmt.Sprint(cur.Posts)).Style(s.FontSize(12.5), s.TextColor(textSoft()))
			case 3:
				ui.Text(creatorMetricText(cur)).Style(s.FontSize(12), s.TextColor(textSoft()), s.MaxLines(1))
			case 4:
				if cur.LatestAt != nil && !cur.LatestAt.IsZero() {
					metaLabel(timeAgo(*cur.LatestAt))
				} else {
					metaLabel("—")
				}
			case 5:
				if d.active.Brief.Matches(cur.Author) {
					accentChip(tr("Tracked")).OnClick(a.action(func() {
						a.toggleBenchmarkAccount(cur.Author)
					}))
				} else {
					quietButton(tr("+ Track")).Style(s.FontSize(11.5)).Disabled(d.busy).OnClick(a.action(func() {
						a.toggleBenchmarkAccount(cur.Author)
					}))
				}
			}
		}).Sort(d.creatorSort).RowHeight(36).Style(s.Height(tableH))
	})
}
