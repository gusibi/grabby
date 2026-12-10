package nativeui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	domainai "go-server/internal/domain/ai"
)

// dailyView is a master-detail page: the rail lists every report generated,
// and the one chosen is read on the right, as an item's reader pane. A narrow
// window drops the rail and stacks the report above the history.
func (a *App) dailyView() ui.Element {
	avail, rail := a.dailyAvail()
	return ui.Row().Style(style.Grow(1), style.Align(style.Stretch)).Children(func() {
		if rail {
			a.dailyRail()
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			// The toolbar spans the pane as a toolbar does; the report below it
			// keeps a reading width and centers in what is left.
			ui.Column().Style(style.Padding(20, 26, 12, 26), style.NoShrink(true), style.Gap(12)).Children(func() {
				a.errorBanner()
				a.dailyToolbar()
			})
			ui.ScrollView().TrackScroll(a.scrollState("page:daily")).Style(style.Grow(1)).Children(func() {
				centeredIn(avail, 940, func() {
					ui.Column().Style(style.Grow(1), style.Padding(0, 26, 32, 26), style.Gap(16)).Children(func() {
						if a.dailyLogsOpen {
							a.dailyTaskLogs()
						} else {
							a.dailyBody()
						}
						if !rail {
							a.dailyHistory()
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
func (a *App) dailyAvail() (float32, bool) {
	avail := a.contentWidth()
	if avail >= 900 {
		return avail - dailyRailWidth, true
	}
	return avail, false
}

func (a *App) dailyToolbar() {
	avail, _ := a.dailyAvail()
	compact := avail < 780
	fields := func() {
		ui.Column().Style(style.Gap(5), style.Width(150), style.NoShrink(true)).Children(func() {
			ui.Text(tr("Date")).Style(style.FontSize(10.5), style.TextColor(textFaint()))
			textInput(&a.dailyDateDraft).OnSubmit(a.action(func() {
				a.chooseDaily(a.dailyDateDraft, a.dailyType)
			})).Style(style.Font("monospace"))

		})
		ui.Column().Style(style.Gap(5), style.Width(120), style.NoShrink(true)).Children(func() {
			ui.Text(tr("Type")).Style(style.FontSize(10.5), style.TextColor(textFaint()))
			labels := []string{tr("Daily digest"), tr("Morning digest"), tr("Evening digest")}
			ids := []string{"daily", "morning", "evening"}
			cur := labels[0]
			for i, id := range ids {
				if a.dailyType == id {
					cur = labels[i]
				}
			}
			selectInput(&cur, labels).OnChange(a.action(func() {
				for i, label := range labels {
					if label == cur {
						a.chooseDaily(a.dailyDate, ids[i])
					}
				}
			}))
		})
	}
	nav := func() {
		quietButton(tr("Previous day")).Style(style.FontSize(12)).OnClick(a.action(func() { a.shiftDaily(-1) }))
		quietButton(tr("Next day")).Style(style.FontSize(12)).OnClick(a.action(func() { a.shiftDaily(1) }))
		quietButton(tr("Today")).Style(style.FontSize(12)).OnClick(a.action(func() {
			a.chooseDaily(time.Now().Format("2006-01-02"), a.dailyType)
		}))
	}
	generate := func() {
		if a.dailyBusy {
			ui.Spinner()
		}
		primaryButton(tr("Generate digest"), a.dailyBusy).OnClick(a.action(func() { a.generateDaily() }))
	}
	extras := func() {
		label := tr("Execution logs")
		if a.dailyLogsOpen {
			label = tr("Back to digest")
		}
		quietButton(label).Style(style.FontSize(12)).OnClick(a.action(func() { a.dailyLogsOpen = !a.dailyLogsOpen }))
		quietButton(tr("Backfill last 7 days")).Style(style.FontSize(12)).OnClick(a.action(func() { a.generateWeek() }))
	}
	if compact {
		// The pane cannot hold fields, navigation and actions in one line, so
		// the day navigation moves under the date fields.
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.End)).Children(func() {
				fields()
				ui.Spacer().Style(style.Grow(1))
				generate()
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				nav()
				ui.Spacer().Style(style.Grow(1))
				extras()
			})
		})
		return
	}
	ui.Row().Style(style.Gap(8), style.Align(style.End)).Children(func() {
		fields()
		nav()
		ui.Spacer().Style(style.Grow(1))
		generate()
		extras()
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
func (a *App) dailyRail() {
	ui.Column().Style(style.Width(dailyRailWidth), style.NoShrink(true), style.BorderColor(style.Palette.Border), style.Background(sidebarBg()), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		ui.Row().Style(style.Padding(14, 16, 10, 16), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(tr("Digest history")).Style(style.FontSize(12.5), style.FontWeight(650), style.Grow(1))
			ui.Text(fmt.Sprint(len(a.dailyList))).Style(style.FontSize(10.5), style.TextColor(textFaint()))
		})
		if len(a.dailyList) == 0 {
			ui.Column().Style(style.Padding(2, 16)).Children(func() {
				hint(tr("No digests yet."))
			})
			return
		}
		ui.ScrollView().TrackScroll(a.scrollState("page:digest-history")).Style(style.Grow(1)).Children(func() {
			ui.Column().Style(style.Padding(4, 8, 12, 8), style.Gap(1)).Children(func() {
				for _, r := range a.dailyList {
					report := r
					selected := report.ReportDate == a.dailyDate && report.ReportType == a.dailyType
					row := ui.ButtonBase().Style(style.Padding(7, 9), style.Radius(8), style.NoShrink(true), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true})).Label(report.ReportDate + " " + reportTypeLabel(report.ReportType))

					row.Style(style.Hover(style.Background(navActive())))
					if selected {
						row.Style(style.Background(navActive()))
					}
					row.OnClick(a.action(func() {
						a.chooseDaily(report.ReportDate, report.ReportType)
					}))
					row.Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Text(report.ReportDate).Style(style.FontSize(10.5), style.Font("monospace"), style.FontWeight(600), style.TextColor(textSoft()))
								ui.Text(reportTypeLabel(report.ReportType)).Style(style.FontSize(10.5), style.TextColor(textFaint()))
								ui.Spacer().Style(style.Grow(1))
								ui.Textf(tr("%d/%d highlights"), report.QualityItems, report.TotalItems).Style(style.FontSize(10), style.TextColor(textFaint()))
							})
							titleColor := textSoft()
							if selected {
								titleColor = style.Palette.Text
							}
							ui.Text(orDefault(report.Title, "Grabby "+reportTypeLabel(report.ReportType))).
								Style(style.FontSize(12), style.TextColor(titleColor), style.LineHeight(1.4), style.MaxLines(2))
						})
					})
				}
			})
		})
	})
}

func (a *App) dailyBody() {
	d := a.daily
	if d == nil || (d.ReportDate != "" && (d.ReportDate != a.dailyDate || d.ReportType != a.dailyType)) {
		// Nothing has come back yet: saying "none" here would contradict the
		// reports the rail beside it lists.
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
			ui.Spinner()
			hint(tr("Loading digest…"))
		})
		return
	}
	if !d.Success || (d.Content == "" && d.HTMLContent == "") {
		a.dailyEmpty()
		return
	}
	title := d.Title
	if title == "" {
		title = "Grabby " + reportTypeLabel(d.ReportType)
	}
	cardSurface(16).Children(func() {
		ui.Column().Style(style.Padding(24, 28), style.Gap(16)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				accentChip(reportTypeLabel(d.ReportType))
				ui.Text(d.ReportDate).Style(style.FontSize(11), style.TextColor(textSoft()), style.Font("monospace"))
				ui.Textf(tr("· %d items · %d highlights"), d.TotalItems, d.QualityItems).Style(style.FontSize(11), style.TextColor(textSoft()))
				ui.Spacer().Style(style.Grow(1))
				if d.ModelUsed != "" {
					softChip(d.ModelUsed)
				}
			})
			ui.Text(title).Style(style.FontSize(24), style.FontWeight(700), style.LineHeight(1.34), style.LetterSpacing(-0.4))

			// Podcast audio & R2 publishing bar
			ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
				if d.AudioPath != "" || d.AudioURL != "" {
					dur := fmt.Sprintf("%02d:%02d", d.AudioDuration/60, d.AudioDuration%60)
					accentChip(fmt.Sprintf(tr("Podcast ready · %s · %s"), dur, orDefault(d.TTSProvider, "tts")))
				} else {
					softChip(tr("No podcast audio yet"))
				}
				if d.R2ReportURL != "" {
					softChip(tr("Published to R2"))
				}
				ui.Spacer().Style(style.Grow(1))
				if a.podcastBusy {
					ui.Spinner()
				}
				quietButtonDisabled(tr("Generate podcast"), a.podcastBusy).Style(style.FontSize(12)).OnClick(a.action(func() {
					date, typ := d.ReportDate, d.ReportType
					a.podcastBusy = true
					go func() {
						err := a.client.generateDailyPodcast(date, typ)
						a.post(func() {
							a.podcastBusy = false
							a.reloadView("daily")
							if err != nil {
								a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
								return
							}
							a.toasts = append(a.toasts, toastMsg{Text: tr("Podcast audio ready")})
						})
					}()
				}))
				quietButtonDisabled(tr("Publish to R2"), a.podcastBusy).Style(style.FontSize(12)).OnClick(a.action(func() {
					date, typ := d.ReportDate, d.ReportType
					a.podcastBusy = true
					go func() {
						err := a.client.publishDailyPodcast(date, typ)
						a.post(func() {
							a.podcastBusy = false
							a.reloadView("daily")
							if err != nil {
								a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
								return
							}
							a.toasts = append(a.toasts, toastMsg{Text: tr("Published to Cloudflare R2")})
						})
					}()
				}))
			})

			switch d.Format {
			case "json":
				// Stored as JSON, shown as a document: sections of the day's
				// items with their summaries, AI comments and scores.
				if !dailyReportDocument(d.Content) {
					hint(tr("This digest could not be parsed. Regenerate it to try again."))
				}
			default:
				markdown.View(domainai.StripDigestPersonalization(d.Content), nil)
			}
		})
	})
}

// dailyEmpty names the gap and offers the newest report, since a day without
// one still leaves months of generated reports in the rail.
func (a *App) dailyEmpty() {
	var newest *ReportListItem
	if len(a.dailyList) > 0 {
		newest = &a.dailyList[0]
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(48)).Children(func() {
		ui.Box().Style(style.Width(52), style.Height(52), style.Radius(26), style.Background(bgSubtle()), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconInbox).Style(style.Width(24), style.Height(24), style.TextColor(textSoft()))
		})
		ui.Text(tr("No %[2]s for %[1]s", a.dailyDate, reportTypeLabel(a.dailyType))).Style(style.FontSize(15), style.FontWeight(600))
		desc := tr("Click “Generate digest” to build it in the background; this page refreshes when it's ready.")
		if newest != nil {
			desc = tr("Latest: %[2]s · %[1]s. Read it first, or generate a digest for this day.", newest.ReportDate, reportTypeLabel(newest.ReportType))
		}
		ui.Text(desc).Style(style.FontSize(12.5), style.TextColor(textSoft()), style.TextAlign(style.Center), style.MaxWidth(420), style.LineHeight(1.5))
		if newest != nil {
			report := *newest
			quietButton(tr("Open latest")).OnClick(a.action(func() {
				a.chooseDaily(report.ReportDate, report.ReportType)
			}))
		}
	})
}

func (a *App) dailyTaskLogs() {
	cardSurface(16).Children(func() {
		ui.Column().Style(style.Padding(18, 22), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
				ui.Text(tr("Execution logs")).Style(style.FontSize(14), style.FontWeight(650))
				ui.Spacer().Style(style.Grow(1))
				all := a.dailyLogsAllReports
				checkboxInput(&all, tr("All dates")).OnChange(a.action(func() {
					a.dailyLogsAllReports = all
					a.taskLogFilter = ""
					a.reloadView("daily")
				}))
				quietButton(tr("Refresh")).Style(style.FontSize(12)).OnClick(a.action(func() { a.reloadView("daily") }))
			})
			if !a.dailyLogsAllReports {
				hint(a.dailyDate + " · " + reportTypeLabel(a.dailyType))
			}
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
				filters := []struct{ ID, Label string }{
					{"all", tr("All")},
					{"daily_report", tr("AI Digest")},
					{"tts_podcast", tr("Podcast TTS")},
					{"r2_publish", tr("R2 Upload")},
				}
				if a.dailyLogsAllReports {
					filters = append(filters, struct{ ID, Label string }{"asr_transcribe", tr("Audio ASR")})
				}
				labels := make([]string, len(filters))
				selected := 0
				for i, f := range filters {
					labels[i] = f.Label
					if a.taskLogFilter == f.ID || (a.taskLogFilter == "" && f.ID == "all") {
						selected = i
					}
				}
				segmentedInput(&selected, labels...).OnChange(a.action(func() {
					a.taskLogFilter = filters[selected].ID
					a.reloadView("daily")
				}))
			})

			if a.loadedView != "daily" && a.loading == "daily" {
				ui.Spinner()
				return
			}
			if a.taskLogs == nil {
				hint(tr("Execution logs are unavailable."))
				return
			}
			if len(a.taskLogs) == 0 {
				hint(tr("No execution logs yet"))
				return
			}

			ui.Column().Style(style.Gap(8)).Children(func() {
				for _, log := range a.taskLogs {
					ui.Column().Style(style.Gap(6), style.Padding(8, 10), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
							switch log.Status {
							case "success":
								accentChip(tr("Success"))
							case "failed":
								dangerChip(tr("Failed"))
							default:
								softChip(tr("Running"))
							}
							softChip(taskTypeLabel(log.TaskType))
							if log.Target != "" {
								ui.Text(log.Target).Style(style.FontSize(12), style.Font("monospace"), style.FontWeight(600))
							}
							ui.Spacer().Style(style.Grow(1))
							if log.DurationMS > 0 {
								ui.Textf("%.1fs", float64(log.DurationMS)/1000.0).Style(style.FontSize(11), style.Font("monospace"), style.TextColor(textFaint()))
							}
							ui.Text(log.StartedAt.Local().Format("01-02 15:04:05")).Style(style.FontSize(11), style.Font("monospace"), style.TextColor(textFaint()))
						})
						if log.ErrorMessage != "" {
							ui.Text(tr("Error details")).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.Danger))
							for _, detail := range strings.Split(taskLogErrorDetail(log), "\n") {
								ui.Text(detail).Style(style.FontSize(12), style.TextColor(textSoft()), style.LineHeight(1.4)).Selectable()
							}
						} else if log.Summary != "" {
							hint(log.Summary)
						}
					})
				}

			})
		})
	})
}

func taskLogErrorDetail(log TaskLog) string {
	if log.TaskType == "tts_podcast" {
		// Older synthesis logs discarded the Edge failure before saving.
		xiaomi, found := strings.CutPrefix(log.ErrorMessage, "xiaomi TTS failed (")
		if found {
			if cause, found := strings.CutSuffix(xiaomi, ") and edge fallback also failed"); found {
				return tr("Xiaomi TTS: %s", cause) + "\n" + tr("Edge fallback failed. This run did not record the cause.")
			}
		}
	}
	return log.ErrorMessage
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

func (a *App) dailyHistory() {
	if len(a.dailyList) == 0 {
		return
	}
	ui.Text(tr("Digest history")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3))
	flatPanel(func() {
		for i, r := range a.dailyList {
			if i > 0 {
				ui.Divider()
			}
			report := r
			row := ui.Row().Style(style.Padding(11, 16), style.Gap(12), style.Align(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true})).Children(func() {
				ui.Text(report.ReportDate).Style(style.FontSize(11), style.Font("monospace"), style.TextColor(textSoft()), style.Width(84))
				softChip(reportTypeLabel(report.ReportType))
				ui.Text(orDefault(report.Title, "Grabby "+reportTypeLabel(report.ReportType))).Style(style.FontSize(12.5), style.Grow(1), style.MaxLines(1))
				ui.Textf("%d / %d", report.QualityItems, report.TotalItems).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.Width(64))
				ui.Text(timeAgo(report.GeneratedAt)).Style(style.FontSize(10.5), style.TextColor(textFaint()), style.Width(70))
			})
			row.Style(style.Hover(style.Background(bgSubtle())))
			row.OnClick(a.action(func() {
				a.chooseDaily(report.ReportDate, report.ReportType)
			}))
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
			a.post(func() {
				a.dailyBusy = false
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
			})
			return
		}
		if _, err := a.client.waitForDaily(date, typ, since, 20*time.Minute); err != nil {
			a.post(func() {
				a.dailyBusy = false
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				a.reloadView("daily")
				a.reloadView("today")
			})
			return
		}
		a.post(func() {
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
		a.post(func() {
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
func dailyReportDocument(raw string) bool {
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
	ui.Column().Style(style.Gap(16)).Children(func() {
		if editor := strings.TrimSpace(doc.Editor); editor != "" {
			ui.Text(tr("Edited by %s", editor)).Style(style.FontSize(11.5), style.TextColor(textSoft()))
		}
		first := true
		for _, k := range keys {
			sec := doc.Sections[k]
			if len(sec.Items) == 0 {
				continue
			}
			if !first {
				ui.Divider()
			}
			first = false
			ui.Column().Style(style.Gap(12)).Children(func() {
				ui.Text(orDefault(sec.Title, tr("Highlights"))).Style(style.FontSize(16), style.FontWeight(650), style.LetterSpacing(-0.2))
				for j, it := range sec.Items {
					if j > 0 {
						ui.Divider()
					}
					dailyReportItem(it)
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

func dailyReportItem(it dailyDocItem) {
	ui.Column().Style(style.Gap(5)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
			ui.Text(it.Title).Style(style.FontSize(14), style.FontWeight(600), style.LineHeight(1.45), style.Grow(1), style.MaxLines(3))
			if s, err := strconv.ParseFloat(strings.TrimSpace(it.Score), 64); err == nil && s > 0 {
				scoreChip(s)
			}
		})
		if sum := cleanDailyText(domainai.StripDigestPersonalization(it.Summary)); sum != "" {
			ui.Text(sum).Style(style.FontSize(12.5), style.TextColor(textSoft()), style.LineHeight(1.65), style.MaxWidth(720))
		}
		if cm := domainai.StripDigestPersonalization(it.Comment); cm != "" {
			ui.Row().Style(style.Background(bgSubtle()), style.Radius(8), style.Padding(7, 10), style.MaxWidth(720)).Children(func() {
				ui.Text(cm).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.LineHeight(1.55))
			})
		}
		if it.Source != "" || it.Link != "" {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				if it.Source != "" {
					ui.Text(it.Source).Style(style.FontSize(10.5), style.TextColor(textFaint()))
				}
				if it.Link != "" {
					link := it.Link
					quietButton(tr("Read original")).Style(style.FontSize(11), style.TextColor(style.Palette.Accent)).OnClick(func() {
						_ = openExternal(link)
					})
				}
			})
		}
	})
}
