package nativeui

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/robfig/cron/v3"
)

type sourceScheduleParts struct {
	zonePrefix string
	zone       string
	body       string
}

func splitSourceSchedule(expression string) sourceScheduleParts {
	expression = normalizedSourceSchedule(expression)
	for _, prefix := range []string{"CRON_TZ=", "TZ="} {
		if rest, ok := strings.CutPrefix(expression, prefix); ok {
			zone, body, _ := strings.Cut(rest, " ")
			return sourceScheduleParts{prefix, zone, strings.TrimSpace(body)}
		}
	}
	return sourceScheduleParts{body: expression}
}

func (s sourceScheduleParts) expression() string {
	if s.zonePrefix != "" {
		return s.zonePrefix + s.zone + " " + s.body
	}
	return s.body
}

func (s sourceScheduleParts) isElapsed() bool {
	return s.body == "@every" || strings.HasPrefix(s.body, "@every ")
}

func (s sourceScheduleParts) renderElapsed(set func(string)) {
	duration := strings.TrimSpace(strings.TrimPrefix(s.body, "@every"))
	ui.Field(tr("Elapsed duration"), func() {
		textInput(&duration).Placeholder("1h30m").Style(style.MaxWidth(180)).OnChange(func() {
			s.body = "@every " + strings.TrimSpace(duration)
			set(s.expression())
		})
	})
	if raw, err := time.ParseDuration(duration); err == nil {
		if effective := cron.Every(raw).Delay; raw != effective {
			ui.Field(tr("Effective interval"), func() {
				ui.Text(effective.String())
			})
		}
	}
	if s.zonePrefix != "" {
		s.renderZone(set)
	}
}

func (s sourceScheduleParts) renderCalendar(set func(string), spec *cron.SpecSchedule, popovers map[string]*ui.Signal[bool]) {
	all := sourceScheduleWildcard
	fields := []struct {
		label    string
		selected uint64
		all      uint64
		min, max int
		names    []string
	}{
		{tr("Minute"), spec.Minute, all.Minute, 0, 59, nil},
		{tr("Hour"), spec.Hour, all.Hour, 0, 23, nil},
		{tr("Day of month"), spec.Dom, all.Dom, 1, 31, nil},
		{tr("Months"), spec.Month, all.Month, 1, 12, nil},
		{tr("Weekdays"), spec.Dow, all.Dow, 0, 6, []string{tr("Sun"), tr("Mon"), tr("Tue"), tr("Wed"), tr("Thu"), tr("Fri"), tr("Sat")}},
	}
	tokens := strings.Fields(s.body)
	expandAlias := len(tokens) != len(fields)
	if expandAlias {
		tokens = make([]string, len(fields))
	}
	format := func(fieldIndex int) string {
		field := fields[fieldIndex]
		if field.selected == field.all {
			return "*"
		}
		return sourceScheduleList(field.selected, field.max+1)
	}
	for i := range fields {
		field := &fields[i]
		if expandAlias {
			tokens[i] = format(i)
		}
		sourceScheduleFieldPicker(field.label, &field.selected, field.min, field.max, field.all, field.names, popovers, func() {
			tokens[i] = format(i)
			s.body = strings.Join(tokens, " ")
			set(s.expression())
		})
	}
	if spec.Dom != all.Dom && spec.Dow != all.Dow {
		hint(tr("Runs when either the day of month or the weekday matches."))
	}
	s.renderZone(set)
}

func (s sourceScheduleParts) renderZone(set func(string)) {
	ui.Field(tr("Time zone"), func() {
		textInput(&s.zone).Placeholder(tr("Server time zone")).Style(style.MaxWidth(220)).OnChange(func() {
			if strings.TrimSpace(s.zone) == "" {
				s.zonePrefix = ""
			} else if s.zonePrefix == "" {
				s.zonePrefix = "CRON_TZ="
			}
			set(s.expression())
		})
	})
}

func sourceScheduleFieldPicker(label string, selected *uint64, min, max int, all uint64, names []string, popovers map[string]*ui.Signal[bool], changed func()) {
	choiceLabel := func(value int) string {
		if names != nil {
			return names[value-min]
		}
		return strconv.Itoa(value)
	}
	summary := tr("Any")
	if *selected != all || all == 0 {
		var values []string
		for value := min; value <= max; value++ {
			if *selected&(1<<value) != 0 {
				values = append(values, choiceLabel(value))
			}
		}
		if len(values) > 8 {
			summary = tr("%d selected", len(values))
		} else {
			summary = strings.Join(values, ", ")
		}
		if summary == "" {
			summary = tr("No values")
		}
	}
	valueMask := uint64(1)<<(max+1) - 1
	ui.Field(label, func() {
		button := ui.Button(summary + "  ▾").Style(style.MaxWidth(300))
		open := popovers[label]
		if open == nil {
			open = ui.NewSignal(false)
			popovers[label] = open
		}
		button.OnClick(func() {
			open.Set(!open.Peek())
		})
		ui.PopoverBase(button, open, func(panel ui.Element) {
			popoverChrome(panel)
			ui.Column().Style(style.Gap(6), style.Padding(5)).Children(func() {
				if all != 0 {
					anyValue := *selected == all
					checkboxInput(&anyValue, tr("Any")).OnChange(func() {
						*selected = all
						if !anyValue {
							// Keeping all slots explicitly selected allows the
							// user to deselect individual values.
							*selected &= valueMask
						}
						changed()
					})
				}
				ui.Box().Style(style.Columns(style.Repeat(8, style.Fr(1))), style.Gap(5), style.Width(394)).Children(func() {
					for value := min; value <= max; value++ {
						sourceScheduleChoice(selected, value, choiceLabel(value), func() { *selected &= valueMask; changed() })
					}
				})
			})
		})
	})
}
