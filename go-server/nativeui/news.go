package nativeui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type adapterInfo struct {
	ID    string
	Label string
	Hint  string
}

var adapters = []adapterInfo{
	{"extract", "Extract page as Markdown", "https://example.com/article"},
	{"twitter-search", "X search", "Keyword, e.g. AI agents"},
	{"twitter-timeline", "X timeline", "for_you or following"},
	{"twitter-likes", "X likes", "Leave empty"},
	{"reddit-subreddit", "Reddit subreddit", "subreddit, e.g. golang"},
	{"reddit-search", "Reddit search", "Keyword"},
	{"reddit-thread", "Reddit thread", "Post URL"},
	{"xhs-search", "Xiaohongshu search", "Keyword"},
	{"xhs-note", "Xiaohongshu note", "Note URL"},
	{"gsc", "Google Search Console", "sites or performance"},
}

func adapterByID(id string) adapterInfo {
	for _, a := range adapters {
		if a.ID == id {
			return a
		}
	}
	return adapters[0]
}

func (a *App) news() ui.Element {
	return ui.ScrollView().TrackScroll(a.scrollState("page:news")).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Padding(24, 30), style.Gap(16)).Children(func() {
			a.errorBanner()

			groups := map[string][]Source{}
			for _, s := range a.sources {
				g := s.Category
				if g == "" {
					g = "未分组"
				}
				groups[g] = append(groups[g], s)
			}

			ui.Text(tr("Source groups")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3))
			if len(groups) == 0 {
				emptyState(tr("No groups yet"), tr("Give your feeds a topic group on the RSS Feeds page first."))
			} else {
				cols := int((a.contentWidth() - 64) / 250)
				if cols < 2 {
					cols = 2
				}
				if cols > 4 {
					cols = 4
				}
				ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(16)).Children(func() {
					for _, name := range groupNames(groups) {
						a.groupCard(name, groups[name])
					}
				})
			}

			a.platformCapture()

			ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
				ui.Text(tr("Recent page captures")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.3), style.Grow(1))
				quietButton(tr("View capture log")).Style(style.FontSize(11)).OnClick(a.action(func() {
					a.captureLogFilter = captureFilterAll
					a.captureLogsOpen = true
					a.reloadView("news")
				}))
			})
			if len(a.captures) == 0 {
				hint(tr("Nothing captured yet. Run “Extract page as Markdown” and results appear here."))
			} else {
				flatPanel(func() {
					for i, cap := range a.captures {
						if i > 0 {
							ui.Divider()
						}
						ui.Row().Style(style.Padding(11, 16), style.Gap(12), style.Align(style.Center)).Children(func() {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
								ui.Text(orDefault(cap.Title, cap.URL)).Style(style.FontSize(12.5), style.FontWeight(550), style.MaxLines(1))
								ui.Text(cap.URL).Style(style.FontSize(10.5), style.TextColor(textSoft()), style.Font("monospace"), style.MaxLines(1))
							})
							capturedAt := cap.UpdatedAt
							if capturedAt.IsZero() {
								capturedAt = cap.CreatedAt
							}
							if !capturedAt.IsZero() {
								local := capturedAt.Local()
								ui.Text(local.Format("01-02 15:04")).Tooltip(local.Format("2006-01-02 15:04:05")).Style(
									style.FontSize(11),
									style.TextColor(textSoft()),
									style.NoShrink(true),
								)
							}
							softChip(fmt.Sprintf(tr("%d characters"), cap.Chars))
							if cap.URL != "" {
								quietButton(tr("Open")).Style(style.FontSize(11)).OnClick(a.action(func() { _ = openExternal(cap.URL) }))
							}
						})
					}
				})
			}
		})
	})
}

// groupNames orders source groups largest first, ties by name. The view is
// rebuilt every frame, so a map's iteration order would make the cards jump.
func groupNames(groups map[string][]Source) []string {
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(groups[names[i]]) != len(groups[names[j]]) {
			return len(groups[names[i]]) > len(groups[names[j]])
		}
		return names[i] < names[j]
	})
	return names
}

// groupDisplayName translates the synthetic group for sources that have none,
// and the built-in category names the server seeds. The stored group name
// stays the key sent to filters.
func groupDisplayName(name string) string {
	if name == "未分组" {
		return tr("Ungrouped")
	}
	return categoryDisplay(name)
}

func (a *App) groupCard(name string, list []Source) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	names := make([]string, 0, len(list))
	for _, s := range list {
		names = append(names, s.Name)
	}
	card := ui.ButtonBase().Style(style.Padding(0), style.Height(118), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(14), style.Cursor(style.CursorPointer), ui.Animate(microTransition()))
	if !t.Dark {
		card = card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: -8, Color: style.Hex("#000000").Alpha(0.09)}))
	}
	card.Style(style.Hover(style.BorderColor(style.Palette.Text.Alpha(0.16))))
	card.Children(func() {
		ui.Column().Style(style.Grow(1), style.Padding(15, 17), style.Gap(6)).Children(func() {
			ui.Text(groupDisplayName(name)).Style(style.FontSize(14), style.FontWeight(650), style.LetterSpacing(-0.2), style.MaxLines(1))
			ui.Textf(trn(len(list), "%d source", "%d sources"), len(list)).Style(style.FontSize(10.5), style.TextColor(textFaint()))
			ui.Text(truncate(strings.Join(names, tr(", ")), 44)).Style(style.FontSize(11), style.TextColor(textSoft()), style.MaxLines(2), style.LineHeight(1.5))
		})
	})
	card.OnClick(a.action(func() {
		f := newFilter()
		f.SourceCategory = name
		a.filters["library"] = f
		a.navigate("library")
		a.reloadView("library")
	}))
}

func (a *App) platformCapture() {
	info := adapterByID(a.adapter)
	cardSurface(16).Children(func() {
		ui.Column().Style(style.Padding(20, 22), style.Gap(12)).Children(func() {
			ui.Text(tr("Platform capture")).Style(style.FontSize(17), style.FontWeight(650), style.LetterSpacing(-0.2))
			hint(tr("Grabby relays the request to your Chrome extension, which runs it in the real browser with your signed-in sessions. Make sure the extension is connected first."))
			ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
				ui.Column().Style(style.Gap(5), style.Width(230), style.NoShrink(true)).Children(func() {
					ui.Text(tr("Action")).Style(style.FontSize(11), style.TextColor(textSoft()))
					labels := make([]string, 0, len(adapters))
					idx := 0
					for i, ad := range adapters {
						labels = append(labels, tr(ad.Label))
						if ad.ID == a.adapter {
							idx = i
						}
					}
					sel := labels[idx]
					selectInput(&sel, labels).OnChange(a.action(func() {
						for i, ad := range adapters {
							if labels[i] == sel {
								a.adapter = ad.ID
								break
							}
						}
					}))
				})
				ui.Column().Style(style.Gap(5), style.Grow(1)).Children(func() {
					ui.Text(tr("Parameters")).Style(style.FontSize(11), style.TextColor(textSoft()))
					textInput(&a.adapterValue).Placeholder(tr(info.Hint))
				})
				connected := a.browserConnected()
				btnLabel := tr("Run capture")
				if a.adapterBusy {
					btnLabel = tr("Capturing…")
				}
				b := primaryButton(btnLabel, a.adapterBusy || !connected)
				if !connected {
					b.Tooltip(tr("Connect the Chrome extension first"))
				}
				b.OnClick(a.action(func() {
					if a.adapterBusy || !a.browserConnected() {
						return
					}
					a.runCapture()
				}))
				if !connected {
					ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						hint(tr("Platform captures need the Chrome extension. Connect it first."))
						quietButton(tr("Open browser devices")).Style(style.FontSize(11)).OnClick(a.action(func() {
							a.navigate("devices")
						}))
					})
				}
			})
			if a.adapterResult != "" {
				ui.Divider()
				ui.Row().Style(style.Align(style.Center)).Children(func() {
					ui.Text(tr("Result")).Style(style.FontSize(12), style.FontWeight(600), style.Grow(1))
					quietButton(tr("Copy")).Style(style.FontSize(11)).OnClick(a.action(func() {
						a.copyText(a.adapterResult)
					}))
					quietButton(tr("Clear")).Style(style.FontSize(11)).OnClick(a.action(func() { a.adapterResult = "" }))
				})
				ui.ScrollView().TrackScroll(a.scrollState("news:result")).Style(style.Height(260)).Children(func() {
					ui.Text(a.adapterResult).Style(style.Font("monospace"), style.FontSize(11), style.MaxWidth(900)).Selectable()
				})
			}
		})
	})
}

func (a *App) runCapture() {
	value := strings.TrimSpace(a.adapterValue)
	a.adapterBusy = true
	a.adapterResult = ""
	adapter := a.adapter
	go func() {
		var raw json.RawMessage
		var err error
		if adapter == "extract" {
			raw, err = a.client.extract(value, adapter)
		} else {
			raw, err = a.client.platformCapture(adapter, value)
		}
		a.post(func() {
			a.adapterBusy = false
			if err != nil {
				a.adapterResult = tr("Capture failed: %s", err.Error())
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				return
			}
			a.adapterResult = prettyJSON(raw)
			a.toasts = append(a.toasts, toastMsg{Text: tr("Capture finished")})
			a.reloadView("news")
		})
	}()
}

func prettyJSON(raw []byte) string {
	if len(raw) == 0 {
		return tr("(empty response)")
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return string(raw)
	}
	s := out.String()
	if len(s) > 60000 {
		s = s[:60000] + "\n" + tr("… (truncated)")
	}
	return s
}

func (a *App) copyText(s string) {
	a.post(func() {
		// Clipboard access needs the view's context; queue a one-shot field read
		// by the view is overkill, so use the app-level clipboard module.
		clipboardWrite(s)
		a.toasts = append(a.toasts, toastMsg{Text: tr("Copied")})
	})
}
