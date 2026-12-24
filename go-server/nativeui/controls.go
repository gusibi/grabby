package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Drafts use plain Go values for validation and for the API payload. Each
// control owns its signal and writes edits back before user callbacks run.
func draftSignal[T comparable](value *T) (*ui.Signal[T], func()) {
	signal := ui.NewSignal(*value)
	return signal, func() { *value = signal.Peek() }
}

func textInput(value *string) *ui.TextInputElement {
	signal, save := draftSignal(value)
	return ui.TextInput(signal).OnChange(save)
}

func textArea(value *string) *ui.TextAreaElement {
	signal, save := draftSignal(value)
	return ui.TextArea(signal).OnChange(save)
}

func searchInput(value *string) *ui.TextInputElement {
	signal, save := draftSignal(value)
	return ui.SearchField(signal).OnChange(save)
}

func selectInput(value *string, labels []string) ui.Element {
	signal, save := draftSignal(value)
	return ui.Select(signal, labels).OnChange(save)
}

func segmentedInput(value *int, labels ...string) ui.Element {
	signal, save := draftSignal(value)
	seg := ui.Segmented(signal, labels...)
	// Each segment fades its checked face and shadow in place; the press
	// answer is a tiny scale, never a width change, so the row never jitters
	// while the choice is made.
	for i := range labels {
		seg.Choice(i).Style(
			ui.Animate(controlTransition()),
			style.Pressed(style.Scale(0.97)),
		)
	}
	return seg.Element.OnChange(save)
}

func checkboxInput(value *bool, label string) ui.Element {
	signal, save := draftSignal(value)
	return ui.Checkbox(signal, label).Style(ui.Animate(microTransition())).OnChange(save)
}

func switchInput(value *bool) ui.Element {
	signal, save := draftSignal(value)
	return ui.Switch(signal, "").Style(ui.Animate(microTransition())).OnChange(save)
}

func collapsibleInput(label string, value *bool, body func()) ui.Element {
	signal, save := draftSignal(value)
	ui.Watch(signal.Get, func(_, _ bool) { save() })
	return ui.Collapsible(label, signal, body)
}

func verticalDivider() ui.Element {
	return ui.Box().Style(style.Width(1), style.Background(style.Palette.Border))
}
