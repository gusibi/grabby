package nativeui

import (
	"strconv"
	"strings"
	"time"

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

func (s sourceScheduleParts) renderElapsed(c *ui.Context, expression *string) {
	duration := strings.TrimSpace(strings.TrimPrefix(s.body, "@every"))
	ui.Field(c, tr("Elapsed duration"), func() {
		if ui.TextInput(c, &duration).Placeholder("1h30m").MaxWidth(180).Changed() {
			s.body = "@every " + strings.TrimSpace(duration)
			*expression = s.expression()
		}
	})
	if raw, err := time.ParseDuration(duration); err == nil {
		if effective := cron.Every(raw).Delay; raw != effective {
			ui.Field(c, tr("Effective interval"), func() {
				ui.Text(c, effective.String())
			})
		}
	}
	if s.zonePrefix != "" {
		s.renderZone(c, expression)
	}
}

func (s sourceScheduleParts) renderCalendar(c *ui.Context, expression *string, spec *cron.SpecSchedule) bool {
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
	changed := false
	for i, field := range fields {
		edited := sourceScheduleFieldPicker(c, field.label, &field.selected, field.min, field.max, field.all, field.names)
		if edited || expandAlias {
			tokens[i] = "*"
			if field.selected != field.all {
				tokens[i] = sourceScheduleList(field.selected, field.max+1)
			}
		}
		changed = changed || edited
	}
	if spec.Dom != all.Dom && spec.Dow != all.Dow {
		hint(c, tr("Runs when either the day of month or the weekday matches."))
	}
	if changed {
		s.body = strings.Join(tokens, " ")
		*expression = s.expression()
	}
	s.renderZone(c, expression)
	return changed
}

func (s sourceScheduleParts) renderZone(c *ui.Context, expression *string) {
	ui.Field(c, tr("Time zone"), func() {
		if ui.TextInput(c, &s.zone).Placeholder(tr("Server time zone")).MaxWidth(220).Changed() {
			if strings.TrimSpace(s.zone) == "" {
				s.zonePrefix = ""
			} else if s.zonePrefix == "" {
				s.zonePrefix = "CRON_TZ="
			}
			*expression = s.expression()
		}
	})
}

func sourceScheduleFieldPicker(c *ui.Context, label string, selected *uint64, min, max int, all uint64, names []string) bool {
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
	changed := false
	valueMask := uint64(1)<<(max+1) - 1
	ui.Field(c, label, func() {
		button := ui.Button(c, summary+"  ▾").MaxWidth(300)
		open := ui.Local(button, "open", func() bool { return false })
		if button.Clicked() {
			*open = !*open
		}
		ui.Popover(c, button, open, func() {
			ui.Column(c).Gap(6).Padding(5).Children(func() {
				if all != 0 {
					anyValue := *selected == all
					if ui.Checkbox(c, &anyValue, tr("Any")).Changed() {
						*selected = all
						if !anyValue {
							// Keeping all slots explicitly selected allows the
							// user to deselect individual values.
							*selected &= valueMask
						}
						changed = true
					}
				}
				ui.Grid(c).Columns(8).Gap(5).Width(394).Children(func() {
					for value := min; value <= max; value++ {
						if sourceScheduleChoice(c, selected, value, choiceLabel(value)) {
							*selected &= valueMask
							changed = true
						}
					}
				})
			})
		})
	})
	return changed
}
