package nativeui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (s *ChatSession) hasVisibleMessages() bool {
	if s == nil {
		return false
	}
	for _, m := range s.Messages {
		if m.Hidden {
			continue
		}
		if m.Role == "user" || strings.TrimSpace(m.Content) != "" {
			return true
		}
	}
	return false
}

// openReaderChat opens the AI dialog for the article in the reader. reset
// starts a fresh conversation with a full reading brief.
func (a *App) openReaderChat(reset bool) {
	it := a.reader.Item
	if it == nil || a.win == nil {
		return
	}
	if a.chat.ItemID != it.ID {
		a.chat.Draft = ""
	}
	a.chat.Open = true
	a.chat.ItemID = it.ID

	s := a.chats[it.ID]
	if s == nil || reset || (!s.Streaming && !s.hasVisibleMessages()) {
		if s != nil {
			s.seq++ // stop late deltas from the old conversation
			if s.cancel != nil {
				s.cancel()
			}
		}
		s = &ChatSession{}
		a.chats[it.ID] = s
		a.chat.Draft = ""
		a.sendReaderChat(it.ID, s, tr("Explain this article."), true)
	}
}

func (a *App) submitReaderChat() {
	it := a.reader.Item
	if it == nil {
		return
	}
	s := a.chats[it.ID]
	if s == nil || s.Streaming {
		return
	}
	text := strings.TrimSpace(a.chat.Draft)
	if text == "" {
		return
	}
	a.chat.Draft = ""
	a.sendReaderChat(it.ID, s, text, false)
}

func (a *App) sendReaderChat(itemID int64, s *ChatSession, text string, hidden bool) {
	if s == nil || s.Streaming || a.win == nil {
		return
	}
	if !hidden && len(s.Messages) == 1 && s.Messages[0].Hidden {
		s.Messages = nil
	}
	s.Messages = append(s.Messages, ChatMessage{Role: "user", Content: text, Hidden: hidden})
	s.Messages = append(s.Messages, ChatMessage{Role: "assistant"})
	a.startReaderChatStream(itemID, s)
}

func (a *App) retryReaderChat() {
	it := a.reader.Item
	if it == nil {
		return
	}
	s := a.chats[it.ID]
	if s == nil || s.Streaming {
		return
	}
	s.Err = ""
	if len(s.Messages) == 0 {
		a.sendReaderChat(it.ID, s, tr("Explain this article."), true)
		return
	}
	if last := len(s.Messages) - 1; s.Messages[last].Role == "assistant" {
		s.Messages[last] = ChatMessage{Role: "assistant"}
	} else {
		s.Messages = append(s.Messages, ChatMessage{Role: "assistant"})
	}
	a.startReaderChatStream(it.ID, s)
}

// startReaderChatStream sends the visible transcript and appends streamed
// deltas to the last assistant message. Updates are throttled so a fast model
// does not rebuild the dialog for every token.
func (a *App) startReaderChatStream(itemID int64, s *ChatSession) {
	s.Err = ""
	s.Streaming = true
	s.seq++
	seq := s.seq
	if s.cancel != nil {
		s.cancel()
	}

	history := make([]ChatMessage, 0, len(s.Messages))
	for _, m := range s.Messages {
		if m.Role == "assistant" && strings.TrimSpace(m.Content) == "" {
			continue
		}
		history = append(history, m)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel

	a.chat.ScrollNext = true
	go func() {
		defer cancel()
		var pending strings.Builder
		lastFlush := time.Now()

		flush := func(streamErr error, modelUsed string, final bool) {
			delta := pending.String()
			pending.Reset()
			a.postChat(func() {
				if seq != s.seq {
					return
				}
				if delta != "" {
					for i := len(s.Messages) - 1; i >= 0; i-- {
						if s.Messages[i].Role == "assistant" {
							s.Messages[i].Content += delta
							break
						}
					}
				}
				if final {
					s.Streaming = false
					s.cancel = nil
					if modelUsed != "" {
						s.ModelUsed = modelUsed
					}
					if streamErr != nil && errors.Is(streamErr, context.Canceled) {
						return
					}
					if streamErr == nil {
						if n := len(s.Messages); n > 0 && s.Messages[n-1].Role == "assistant" && strings.TrimSpace(s.Messages[n-1].Content) == "" {
							streamErr = fmt.Errorf("%s", tr("The model returned nothing."))
						}
					}
					if streamErr != nil {
						s.Err = streamErr.Error()
						if n := len(s.Messages); n > 0 && s.Messages[n-1].Role == "assistant" && strings.TrimSpace(s.Messages[n-1].Content) == "" {
							s.Messages = s.Messages[:n-1]
						}
					}
				}
				if a.chat.Open && a.chat.ItemID == itemID {
					a.chat.ScrollNext = true
				}
			})
		}

		model, err := a.client.streamChat(ctx, itemID, history, func(delta string) {
			pending.WriteString(delta)
			if time.Since(lastFlush) >= 70*time.Millisecond {
				lastFlush = time.Now()
				flush(nil, "", false)
			}
		})
		flush(err, model, true)
	}()
}

func (a *App) readerChatDialog() {
	c := ui.Current()
	if !a.chat.Open || a.reader.Item == nil {
		return
	}
	it := *a.reader.Item
	s := a.chats[it.ID]
	if s == nil {
		s = &ChatSession{}
		a.chats[it.ID] = s
	}

	windowSize := c.Size().Get()
	winW, winH := windowSize.Width, windowSize.Height
	w := float32(760)
	if winW-120 < w {
		w = winW - 120
	}
	if w < 380 {
		w = 380
	}
	h := float32(700)
	if winH-120 < h {
		h = winH - 120
	}
	if h < 420 {
		h = 420
	}

	ui.DialogBase(a.dialogOpen(&a.chat.Open), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.Hex("#000000").Alpha(0.48)))
		panel.Style(style.Width(w), style.Height(h), style.Radius(16), style.Overflow(style.Clip),
			style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Shadow(style.BoxShadow{Y: 24, Blur: 70, Spread: -18, Color: style.Hex("#000000").Alpha(0.55)}),
			ui.Animate(overlayTransition()), overlayEnter)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Dynamic(func() { a.chatRevision.Get(); a.readerChatHeader(it, s) })
			ui.Divider()
			ui.Dynamic(func() { a.chatRevision.Get(); a.readerChatTranscript(s) })
			ui.Divider()
			a.readerChatComposer(s)
		})
	})
}

func (a *App) readerChatHeader(it Item, s *ChatSession) {
	ui.Row().Style(style.Padding(16, 20, 14, 20), style.Gap(10), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(26), style.Height(26), style.Radius(8), style.Background(style.Palette.Accent.Alpha(0.12)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconSparkle).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Accent))
		})
		ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(tr("AI explain")).Style(style.FontSize(15.5), style.FontWeight(650), style.LetterSpacing(-0.2))
			ui.Text(truncate(orDefault(it.Title, tr("Untitled")), 52)).Style(style.FontSize(11.5), style.TextColor(textSoft()), style.MaxLines(1))
		})
		if s.ModelUsed != "" {
			softChip(truncate(displayModel(s.ModelUsed), 26))
		}
		iconButton(iconRefresh, tr("Re-explain")).OnClick(a.action(func() {
			a.openReaderChat(true)
		}))
		iconButton(iconClose, tr("Close")).OnClick(a.action(func() {
			a.chat.Open = false
		}))
	})
}

func (a *App) readerChatTranscript(s *ChatSession) {
	ui.ScrollView().TrackScroll(a.scrollState("chat")).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Padding(20, 22, 18, 22), style.Gap(18)).Children(func() {
			visible := 0
			for i, m := range s.Messages {
				if m.Hidden {
					continue
				}
				visible++
				last := i == len(s.Messages)-1
				readerChatMessage(m, s.Streaming && last)
			}
			if visible == 0 && !s.Streaming {
				hint(tr("Tap “Re-explain” to have the AI start from this article."))
			}
			if s.Err != "" {
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Text(s.Err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Grow(1), style.MaxLines(3))
					quietButton(tr("Retry")).Style(style.FontSize(11.5)).OnClick(a.action(func() {
						a.retryReaderChat()
					}))
				})
			}
			if a.chat.ScrollNext {
				a.chat.ScrollNext = false
				ui.Box().Style(style.Width(1), style.Height(1)).ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.End, Animation: &scrollSmooth})
			}
		})
	})
}

func readerChatMessage(m ChatMessage, streaming bool) {
	if m.Role == "user" {
		ui.Row().Style(style.Justify(style.End)).Children(func() {
			ui.Column().Style(style.MaxWidth(540), style.Padding(9, 13), style.Radius(13), style.Background(style.Palette.Accent.Alpha(0.1))).Children(func() {
				ui.Text(m.Content).Style(style.FontSize(13), style.LineHeight(1.55))
			})
		})
		return
	}

	ui.Column().Style(style.Gap(7)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(iconSparkle).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.Accent))
			ui.Text("Grabby AI").Style(style.FontSize(10.5), style.FontWeight(650), style.TextColor(textSoft()), style.LetterSpacing(0.2))
		})
		if strings.TrimSpace(m.Content) == "" && streaming {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				ui.Text(tr("Reading this article…")).Style(style.FontSize(12), style.TextColor(textSoft()))
			})
			return
		}
		if strings.TrimSpace(m.Content) != "" {
			markdown.View(m.Content, nil)
		}
		if streaming {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				ui.Text(tr("Generating…")).Style(style.FontSize(11), style.TextColor(textFaint()))
			})
		}
	})
}

func (a *App) readerChatComposer(session *ChatSession) {
	item := a.reader.Item
	if item == nil {
		return
	}
	draft, save := draftSignal(&a.chat.Draft)
	disabled := func() bool { a.chatRevision.Get(); return session.Streaming || strings.TrimSpace(draft.Get()) == "" }
	send := func() {
		if text := strings.TrimSpace(draft.Peek()); text != "" && !session.Streaming {
			draft.Set("")
			save()
			a.sendReaderChat(item.ID, session, text, false)
			a.invalidateView()
		}
	}
	ui.Column().Style(style.Padding(14, 18, 16, 18), style.Gap(7), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
			ui.TextArea(draft).Placeholder(tr("Ask a follow-up about this article, e.g. what evidence supports this?")).
				OnChange(save).OnSubmit(send).OnTextKey(func(key ui.TextKey) bool {
				if key.Key == ui.KeyEnter && key.Mods == 0 {
					send()
					return true
				}
				return false
			}).Style(style.Height(62), style.Grow(1))
			primaryButton(tr("Send"), false).Disabled(disabled).OnClick(send)
		})
		hint(tr("Enter to send · Shift+Enter for a new line · The AI answers only from this article"))
	})
}
