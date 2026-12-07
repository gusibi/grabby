package nativeui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// dailyView is a master-detail page: the rail lists every report generated,
// and the one chosen is read on the right, as an item's reader pane. A narrow
// window drops the rail and stacks the report above the history.
func (a *App) dailyView(c *ui.Context) ui.Element {
	avail, rail := a.dailyAvail(c)
	return ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
		if rail {
			a.dailyRail(c)
		}
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			// The toolbar spans the pane as a toolbar does; the report below it
			// keeps a reading width and centers in what is left.
			ui.Column(c).Padding(20, 26, 12, 26).Shrink(0).Gap(12).Children(func() {
				a.errorBanner(c)
				a.dailyToolbar(c)
			})
			ui.Scroll(c).Grow(1).Children(func() {
				centeredIn(c, avail, 940, func() {
					ui.Column(c).Grow(1).Padding(0, 26, 32, 26).Gap(16).Children(func() {
						a.dailyBody(c)
						a.dailyTaskLogs(c)
						if !rail {
							a.dailyHistory(c)
						}
					})
				})
			})
		})
	})
}

const dailyRailWidth = 273

// dailyAvail is the width the report pane gets, and whether the history rail
// is shown beside it.
func (a *App) dailyAvail(c *ui.Context) (float32, bool) {
	avail := a.contentWidth(c)
	if avail >= 900 {
		return avail - dailyRailWidth, true
	}
	return avail, false
}

func (a *App) dailyToolbar(c *ui.Context) {
	avail, _ := a.dailyAvail(c)
	compact := avail < 780
	fields := func() {
		ui.Column(c).Gap(5).Width(150).Shrink(0).Children(func() {
			ui.Text(c, tr("Date")).FontSize(10.5).TextColor(textFaint(c))
			if ui.TextInput(c, &a.dailyDateDraft).Font("monospace").Submitted() {
				a.chooseDaily(a.dailyDateDraft, a.dailyType)
			}
		})
		ui.Column(c).Gap(5).Width(120).Shrink(0).Children(func() {
			ui.Text(c, tr("Type")).FontSize(10.5).TextColor(textFaint(c))
			labels := []string{tr("Daily digest"), tr("Morning digest"), tr("Evening digest")}
			ids := []string{"daily", "morning", "evening"}
			cur := labels[0]
			for i, id := range ids {
				if a.dailyType == id {
					cur = labels[i]
				}
			}
			if ui.Select(c, &cur, labels).Changed() {
				for i, label := range labels {
					if label == cur {
						a.chooseDaily(a.dailyDate, ids[i])
					}
				}
			}
		})
	}
	nav := func() {
		quietButton(c, tr("Previous day")).FontSize(12).OnClick(func() { a.shiftDaily(-1) })
		quietButton(c, tr("Next day")).FontSize(12).OnClick(func() { a.shiftDaily(1) })
		quietButton(c, tr("Today")).FontSize(12).OnClick(func() {
			a.chooseDaily(time.Now().Format("2006-01-02"), a.dailyType)
		})
	}
	generate := func() {
		if a.dailyBusy {
			ui.Spinner(c)
		}
		primaryButton(c, tr("Generate digest"), a.dailyBusy).OnClick(func() { a.generateDaily() })
	}
	week := func() {
		quietButton(c, tr("Backfill last 7 days")).FontSize(12).OnClick(func() { a.generateWeek() })
	}
	if compact {
		// The pane cannot hold fields, navigation and actions in one line, so
		// the day navigation moves under the date fields.
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
				fields()
				ui.Spacer(c).Grow(1)
				generate()
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				nav()
				ui.Spacer(c).Grow(1)
				week()
			})
		})
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
		fields()
		nav()
		ui.Spacer(c).Grow(1)
		generate()
		week()
	})
}

func (a *App) shiftDaily(delta int) {
	t, err := time.Parse("2006-01-02", a.dailyDate)
	if err != nil {
		t = time.Now()
	}
	a.chooseDaily(t.AddDate(0, 0, delta).Format("2006-01-02"), a.dailyType)
}

// chooseDaily is the user's own pick of a day and type: from then on the page
// shows exactly what was asked for, generated or not.
func (a *App) chooseDaily(date, typ string) {
	if date != a.dailyDate || typ != a.dailyType {
		a.daily = nil
	}
	a.dailyDate, a.dailyType = date, typ
	a.dailyDateDraft = date
	a.dailyPicked = true
	a.reloadView("daily")
}

// dailyRail lists the generated reports, newest first, as the reader's item
// list does: pick a day and it opens on the right.
func (a *App) dailyRail(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(dailyRailWidth).Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(t.Border).
		Background(sidebarBg(c)).Children(func() {
		ui.Row(c).Padding(14, 16, 10, 16).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Digest history")).FontSize(12.5).FontWeight(650).Grow(1)
			ui.Text(c, fmt.Sprint(len(a.dailyList))).FontSize(10.5).TextColor(textFaint(c))
		})
		if len(a.dailyList) == 0 {
			ui.Column(c).Padding(2, 16).Children(func() {
				hint(c, tr("No digests yet."))
			})
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(4, 8, 12, 8).Gap(1).Children(func() {
				for _, r := range a.dailyList {
					report := r
					selected := report.ReportDate == a.dailyDate && report.ReportType == a.dailyType
					row := ui.ButtonBase(c).Padding(7, 9).Radius(8).Shrink(0).Cursor(ui.CursorPointer).
						Label(report.ReportDate + " " + reportTypeLabel(report.ReportType)).
						Transition(ui.ElementTransition{Duration: 150 * time.Millisecond})
					if selected || row.Hovered() {
						row.Background(navActive(c))
					}
					row.OnClick(func() {
						a.chooseDaily(report.ReportDate, report.ReportType)
					})
					row.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, report.ReportDate).FontSize(10.5).Font("monospace").FontWeight(600).TextColor(textSoft(c))
								ui.Text(c, reportTypeLabel(report.ReportType)).FontSize(10.5).TextColor(textFaint(c))
								ui.Spacer(c).Grow(1)
								ui.Text(c, fmt.Sprintf(tr("%d/%d highlights"), report.QualityItems, report.TotalItems)).FontSize(10).TextColor(textFaint(c))
							})
							titleColor := textSoft(c)
							if selected {
								titleColor = t.Text
							}
							ui.Text(c, orDefault(report.Title, "Grabby "+reportTypeLabel(report.ReportType))).
								FontSize(12).TextColor(titleColor).LineHeight(1.4).MaxLines(2)
						})
					})
				}
			})
		})
	})
}

func (a *App) dailyBody(c *ui.Context) {
	d := a.daily
	if d == nil || (d.ReportDate != "" && (d.ReportDate != a.dailyDate || d.ReportType != a.dailyType)) {
		// Nothing has come back yet: saying "none" here would contradict the
		// reports the rail beside it lists.
		ui.Column(c).Fill().Center().Gap(10).Children(func() {
			ui.Spinner(c)
			hint(c, tr("Loading digest…"))
		})
		return
	}
	if !d.Success || (d.Content == "" && d.HTMLContent == "") {
		a.dailyEmpty(c)
		return
	}
	title := d.Title
	if title == "" {
		title = "Grabby " + reportTypeLabel(d.ReportType)
	}
	cardSurface(c, 16).Children(func() {
		ui.Column(c).Padding(24, 28).Gap(16).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				accentChip(c, reportTypeLabel(d.ReportType))
				ui.Text(c, d.ReportDate).FontSize(11).TextColor(textSoft(c)).Font("monospace")
				ui.Text(c, fmt.Sprintf(tr("· %d items · %d highlights"), d.TotalItems, d.QualityItems)).FontSize(11).TextColor(textSoft(c))
				ui.Spacer(c).Grow(1)
				if d.ModelUsed != "" {
					softChip(c, d.ModelUsed)
				}
			})
			ui.Text(c, title).FontSize(24).FontWeight(700).LineHeight(1.34).LetterSpacing(-0.4)

			// Podcast audio & R2 publishing bar
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				if d.AudioPath != "" || d.AudioURL != "" {
					dur := fmt.Sprintf("%02d:%02d", d.AudioDuration/60, d.AudioDuration%60)
					accentChip(c, fmt.Sprintf(tr("Podcast ready · %s · %s"), dur, orDefault(d.TTSProvider, "tts")))
				} else {
					softChip(c, tr("No podcast audio yet"))
				}
				if d.R2ReportURL != "" {
					softChip(c, tr("Published to R2"))
				}
				ui.Spacer(c).Grow(1)
				if a.podcastBusy {
					ui.Spinner(c)
				}
				quietButtonDisabled(c, tr("Generate podcast"), a.podcastBusy).FontSize(12).OnClick(func() {
					date, typ := d.ReportDate, d.ReportType
					a.podcastBusy = true
					go func() {
						err := a.client.generateDailyPodcast(date, typ)
						a.win.Update(func() {
							a.podcastBusy = false
							if err != nil {
								a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
								return
							}
							a.toasts = append(a.toasts, toastMsg{Text: tr("Podcast audio ready")})
							a.reloadView("daily")
						})
					}()
				})
				quietButtonDisabled(c, tr("Publish to R2"), a.podcastBusy).FontSize(12).OnClick(func() {
					date, typ := d.ReportDate, d.ReportType
					a.podcastBusy = true
					go func() {
						err := a.client.publishDailyPodcast(date, typ)
						a.win.Update(func() {
							a.podcastBusy = false
							if err != nil {
								a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
								return
							}
							a.toasts = append(a.toasts, toastMsg{Text: tr("Published to Cloudflare R2")})
							a.reloadView("daily")
						})
					}()
				})
			})

			switch d.Format {
			case "json":
				// Stored as JSON, shown as a document: sections of the day's
				// items with their summaries, AI comments and scores.
				if !dailyReportDocument(c, d.Content) {
					hint(c, tr("This digest could not be parsed. Regenerate it to try again."))
				}
			default:
				markdown.View(c, d.Content, nil)
			}
		})
	})
}

// dailyEmpty names the gap and offers the newest report, since a day without
// one still leaves months of generated reports in the rail.
func (a *App) dailyEmpty(c *ui.Context) {
	var newest *ReportListItem
	if len(a.dailyList) > 0 {
		newest = &a.dailyList[0]
	}
	ui.Column(c).Fill().Center().Gap(10).Padding(48).Children(func() {
		ui.Box(c).Size(52, 52).Radius(26).Background(bgSubtle(c)).Center().Children(func() {
			ui.Icon(c, iconInbox).Size(24, 24).TextColor(textSoft(c))
		})
		ui.Text(c, tr("No %[2]s for %[1]s", a.dailyDate, reportTypeLabel(a.dailyType))).FontSize(15).FontWeight(600)
		desc := tr("Click “Generate digest” to build it in the background; this page refreshes when it's ready.")
		if newest != nil {
			desc = tr("Latest: %[2]s · %[1]s. Read it first, or generate a digest for this day.", newest.ReportDate, reportTypeLabel(newest.ReportType))
		}
		ui.Text(c, desc).FontSize(12.5).TextColor(textSoft(c)).TextAlign(ui.Center).MaxWidth(420).LineHeight(1.5)
		if newest != nil {
			report := *newest
			if quietButton(c, tr("Open latest")).Clicked() {
				a.chooseDaily(report.ReportDate, report.ReportType)
			}
		}
	})
}

func (a *App) dailyTaskLogs(c *ui.Context) {
	t := c.Theme()
	cardSurface(c, 16).Children(func() {
		ui.Column(c).Padding(18, 22).Gap(12).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, tr("Execution logs")).FontSize(14).FontWeight(650)
				ui.Spacer(c).Grow(1)
				filters := []struct{ ID, Label string }{
					{"all", tr("All")},
					{"daily_report", tr("AI Digest")},
					{"tts_podcast", tr("Podcast TTS")},
					{"r2_publish", tr("R2 Upload")},
					{"asr_transcribe", tr("Audio ASR")},
				}
				labels := make([]string, len(filters))
				selected := 0
				for i, f := range filters {
					labels[i] = f.Label
					if a.taskLogFilter == f.ID || (a.taskLogFilter == "" && f.ID == "all") {
						selected = i
					}
				}
				if ui.Segmented(c, &selected, labels...).Changed() {
					a.taskLogFilter = filters[selected].ID
					a.reloadView("daily")
				}
				quietButton(c, tr("Refresh")).FontSize(12).OnClick(func() { a.reloadView("daily") })
			})

			if len(a.taskLogs) == 0 {
				hint(c, tr("No execution logs yet"))
				return
			}

			ui.Column(c).Gap(8).Children(func() {
				for _, log := range a.taskLogs {
					ui.Row(c).Gap(8).Padding(8, 10).Radius(8).BorderWidth(1).BorderColor(t.Border).AlignItems(ui.Center).Wrap().Children(func() {
						switch log.Status {
						case "success":
							accentChip(c, tr("Success"))
						case "failed":
							dangerChip(c, tr("Failed"))
						default:
							softChip(c, tr("Running"))
						}
						softChip(c, taskTypeLabel(log.TaskType))
						if log.Target != "" {
							ui.Text(c, log.Target).FontSize(12).Font("monospace").FontWeight(600)
						}
						msg := log.Summary
						if log.ErrorMessage != "" {
							msg = log.ErrorMessage
						}
						if msg != "" {
							ui.Text(c, msg).FontSize(12).TextColor(textSoft(c)).Grow(1).MaxLines(2)
						} else {
							ui.Spacer(c).Grow(1)
						}
						if log.DurationMS > 0 {
							ui.Text(c, fmt.Sprintf("%.1fs", float64(log.DurationMS)/1000.0)).FontSize(11).Font("monospace").TextColor(textFaint(c))
						}
						ui.Text(c, log.StartedAt.Local().Format("01-02 15:04:05")).FontSize(11).Font("monospace").TextColor(textFaint(c))
					})
				}
			})
		})
	})
}

func taskTypeLabel(t string) string {
	switch t {
	case "daily_report":
		return tr("AI Digest")
	case "tts_podcast":
		return tr("Podcast TTS")
	case "r2_publish":
		return tr("R2 Upload")
	case "asr_transcribe":
		return tr("Audio ASR")
	default:
		return t
	}
}

func (a *App) dailyHistory(c *ui.Context) {
	if len(a.dailyList) == 0 {
		return
	}
	ui.Text(c, tr("Digest history")).FontSize(17).FontWeight(650).LetterSpacing(-0.3)
	flatPanel(c, func() {
		for i, r := range a.dailyList {
			if i > 0 {
				ui.Divider(c)
			}
			report := r
			row := ui.Row(c).Padding(11, 16).Gap(12).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				Transition(ui.ElementTransition{Duration: 150 * time.Millisecond}).Children(func() {
				ui.Text(c, report.ReportDate).FontSize(11).Font("monospace").TextColor(textSoft(c)).Width(84)
				softChip(c, reportTypeLabel(report.ReportType))
				ui.Text(c, orDefault(report.Title, "Grabby "+reportTypeLabel(report.ReportType))).FontSize(12.5).Grow(1).MaxLines(1)
				ui.Text(c, fmt.Sprintf("%d / %d", report.QualityItems, report.TotalItems)).FontSize(10.5).TextColor(textFaint(c)).Width(64)
				ui.Text(c, timeAgo(report.GeneratedAt)).FontSize(10.5).TextColor(textFaint(c)).Width(70)
			})
			if row.Hovered() {
				row.Background(bgSubtle(c))
			}
			row.OnClick(func() {
				a.chooseDaily(report.ReportDate, report.ReportType)
			})
		}
	})
}

func (a *App) generateDaily() {
	a.generateReport(a.dailyDate, a.dailyType)
}

// generateReport starts a background generation and waits for the report to
// actually land. The server answers as soon as the job is queued, so reloading
// right away would keep showing the previous report.
func (a *App) generateReport(date, typ string) {
	if a.dailyBusy {
		return
	}
	a.dailyBusy = true
	go func() {
		// Anything the server writes after this instant is the new report.
		since := time.Now()
		if err := a.client.generateDaily(date, typ); err != nil {
			a.win.Update(func() {
				a.dailyBusy = false
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
			})
			return
		}
		if _, err := a.client.waitForDaily(date, typ, since, 20*time.Minute); err != nil {
			a.win.Update(func() {
				a.dailyBusy = false
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				a.reloadView("daily")
				a.reloadView("today")
			})
			return
		}
		a.win.Update(func() {
			a.dailyBusy = false
			a.toasts = append(a.toasts, toastMsg{Text: tr("Digest ready")})
			a.reloadView("daily")
			a.reloadView("today")
		})
	}()
}

func (a *App) generateWeek() {
	start := time.Now()
	typ := a.dailyType
	a.dailyBusy = true
	go func() {
		var firstErr error
		for i := 0; i < 7; i++ {
			date := start.AddDate(0, 0, -i).Format("2006-01-02")
			if err := a.client.generateDaily(date, typ); err != nil && firstErr == nil {
				firstErr = err
			}
			time.Sleep(300 * time.Millisecond)
		}
		a.win.Update(func() {
			a.dailyBusy = false
			if firstErr != nil {
				a.toasts = append(a.toasts, toastMsg{Text: firstErr.Error(), Error: true})
				return
			}
			a.toasts = append(a.toasts, toastMsg{Text: tr("Backfill queued for the last 7 days")})
			a.reloadView("daily")
		})
	}()
}

// dailyDoc mirrors the stored JSON of a report: a payload of sections, each
// holding the day's items, so the view can lay them out as a page.
type dailyDoc struct {
	Title    string                     `json:"title"`
	Date     string                     `json:"date"`
	Editor   string                     `json:"editor"`
	Overview string                     `json:"overview"`
	Sections map[string]dailyDocSection `json:"sections"`
}

type dailyDocSection struct {
	Title string         `json:"title"`
	Items []dailyDocItem `json:"items"`
}

type dailyDocItem struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Source  string `json:"source"`
	Link    string `json:"link"`
	Score   string `json:"score"`
	Comment string `json:"comment"`
}

// dailyReportDocument renders a JSON report as readable sections and returns
// whether it could: the content is stored as JSON but a reader never sees it.
func dailyReportDocument(c *ui.Context, raw string) bool {
	var doc dailyDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || len(doc.Sections) == 0 {
		return false
	}
	keys := make([]string, 0, len(doc.Sections))
	for k := range doc.Sections {
		keys = append(keys, k)
	}
	// A digest leads with the editor's top picks; the stats panel belongs at
	// the bottom, not above the headlines.
	sort.SliceStable(keys, func(i, j int) bool {
		ri, rj := dailySectionRank(keys[i]), dailySectionRank(keys[j])
		if ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	ui.Column(c).Gap(16).Children(func() {
		if editor := strings.TrimSpace(doc.Editor); editor != "" {
			ui.Text(c, tr("Edited by %s", editor)).FontSize(11.5).TextColor(textSoft(c))
		}
		first := true
		for _, k := range keys {
			sec := doc.Sections[k]
			if len(sec.Items) == 0 {
				continue
			}
			if !first {
				ui.Divider(c)
			}
			first = false
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, orDefault(sec.Title, tr("Highlights"))).FontSize(16).FontWeight(650).LetterSpacing(-0.2)
				for j, it := range sec.Items {
					if j > 0 {
						ui.Divider(c)
					}
					dailyReportItem(c, it)
				}
			})
		}
	})
	return true
}

// dailySectionRank orders sections for reading: the day's headlines first, the
// stats panel last, everything else in between in key order.
func dailySectionRank(key string) int {
	switch key {
	case "headline":
		return 0
	case "dashboard":
		return 2
	default:
		return 1
	}
}

// dailyLink matches a markdown link. Report summaries from the generator
// sometimes carry "[阅读原文](url)" mid-sentence, and a reader should not see
// the syntax: the item's own link is a button below the text.
var dailyLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

func cleanDailyText(s string) string {
	s = dailyLink.ReplaceAllStringFunc(s, func(m string) string {
		label := dailyLink.FindStringSubmatch(m)[1]
		if label := strings.TrimSpace(dailyLink.FindStringSubmatch(m)[1]); label == tr("Read original") || label == "阅读原文" {
			return ""
		}
		return label
	})
	return strings.Join(strings.Fields(s), " ")
}

func dailyReportItem(c *ui.Context, it dailyDocItem) {
	t := c.Theme()
	ui.Column(c).Gap(5).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Text(c, it.Title).FontSize(14).FontWeight(600).LineHeight(1.45).Grow(1).MaxLines(3)
			if s, err := strconv.ParseFloat(strings.TrimSpace(it.Score), 64); err == nil && s > 0 {
				scoreChip(c, s)
			}
		})
		if sum := cleanDailyText(strings.TrimSpace(it.Summary)); sum != "" {
			ui.Text(c, sum).FontSize(12.5).TextColor(textSoft(c)).LineHeight(1.65).MaxWidth(720)
		}
		if cm := strings.TrimSpace(it.Comment); cm != "" {
			ui.Row(c).Background(bgSubtle(c)).Radius(8).Padding(7, 10).MaxWidth(720).Children(func() {
				ui.Text(c, cm).FontSize(11.5).TextColor(t.TextMuted).LineHeight(1.55)
			})
		}
		if it.Source != "" || it.Link != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if it.Source != "" {
					ui.Text(c, it.Source).FontSize(10.5).TextColor(textFaint(c))
				}
				if it.Link != "" {
					link := it.Link
					if quietButton(c, tr("Read original")).FontSize(11).TextColor(t.Accent).Clicked() {
						_ = openExternal(link)
					}
				}
			})
		}
	})
}
