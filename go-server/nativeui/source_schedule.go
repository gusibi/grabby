package nativeui

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/robfig/cron/v3"
)

const defaultSourceSchedule = "0 * * * *"

type sourceScheduleMode int

const (
	scheduleByMinute sourceScheduleMode = iota
	scheduleByHour
	scheduleAtHours
	scheduleWeekly
	scheduleMonthly
	scheduleCustom
	scheduleElapsed
)

type sourceScheduleDraft struct {
	mode     sourceScheduleMode
	interval int
	hour     int
	hours    uint64
	minute   int
	weekdays uint64
	days     uint64
}

func normalizedSourceSchedule(expression string) string {
	if expression = strings.TrimSpace(expression); expression == "" {
		return defaultSourceSchedule
	}
	return expression
}

func parseSourceSchedule(expression string) (cron.Schedule, error) {
	expression = normalizedSourceSchedule(expression)
	// robfig/cron expects a space after a timezone prefix and panics if it is missing.
	if (strings.HasPrefix(expression, "TZ=") || strings.HasPrefix(expression, "CRON_TZ=")) && !strings.Contains(expression, " ") {
		return nil, errors.New("missing schedule after timezone")
	}
	return cron.ParseStandard(expression)
}

var sourceScheduleWildcard = func() cron.SpecSchedule {
	schedule, _ := cron.ParseStandard("* * * * *")
	return *schedule.(*cron.SpecSchedule)
}()

func sourceScheduleControls(expression string, parsed cron.Schedule) sourceScheduleDraft {
	draft := sourceScheduleDraft{mode: scheduleCustom, interval: 1, hours: 1, days: 1 << 1, weekdays: 1 << 1}
	spec, ok := parsed.(*cron.SpecSchedule)
	expression = strings.TrimSpace(expression)
	if !ok || strings.HasPrefix(expression, "TZ=") || strings.HasPrefix(expression, "CRON_TZ=") {
		return draft
	}

	all := sourceScheduleWildcard
	if spec.Month != all.Month {
		return draft
	}
	fixedMinute := bits.OnesCount64(spec.Minute) == 1
	fixedHour := bits.OnesCount64(spec.Hour) == 1
	if fixedMinute {
		draft.minute = bits.TrailingZeros64(spec.Minute)
	}
	if fixedHour {
		draft.hour = bits.TrailingZeros64(spec.Hour)
		draft.hours = spec.Hour
	}

	switch {
	case spec.Dom == all.Dom && spec.Dow == all.Dow:
		if spec.Hour == all.Hour {
			if step := sourceScheduleStep(spec.Minute, all.Minute, 60); step > 0 {
				draft.mode, draft.interval = scheduleByMinute, step
				return draft
			}
		}
		if fixedMinute {
			// Keep explicit hour lists and ranges in the picker, even when
			// they happen to form a regular interval.
			fields := strings.Fields(expression)
			hourStep := len(fields) == 5 && strings.Contains(fields[1], "/") && !strings.Contains(fields[1], ",")
			step := sourceScheduleStep(spec.Hour, all.Hour, 24)
			if spec.Hour == all.Hour || (hourStep && step > 0) {
				draft.mode, draft.interval = scheduleByHour, step
			} else if spec.Hour > 0 && spec.Hour < 1<<24 {
				draft.mode, draft.hours = scheduleAtHours, spec.Hour
			}
		}
	case fixedMinute && fixedHour:
		switch {
		case spec.Dom == all.Dom && spec.Dow > 0 && spec.Dow < 1<<7:
			draft.mode, draft.weekdays = scheduleWeekly, spec.Dow
		case spec.Dow == all.Dow && spec.Dom > 0 && spec.Dom < 1<<32:
			draft.mode, draft.days = scheduleMonthly, spec.Dom
		}
	}
	return draft
}

// A visual interval starts at slot zero and repeats within the hour or day.
func sourceScheduleStep(field, wildcard uint64, limit int) int {
	if field == wildcard {
		return 1
	}
	step := bits.TrailingZeros64(field &^ 1)
	if step >= limit {
		return 0
	}
	var expected uint64
	for slot := 0; slot < limit; slot += step {
		expected |= 1 << slot
	}
	if field == expected {
		return step
	}
	return 0
}

func (d sourceScheduleDraft) expression() string {
	interval := "*"
	if d.interval > 1 {
		interval = fmt.Sprintf("*/%d", d.interval)
	}
	switch d.mode {
	case scheduleByMinute:
		return interval + " * * * *"
	case scheduleByHour:
		return fmt.Sprintf("%d %s * * *", d.minute, interval)
	case scheduleAtHours:
		return fmt.Sprintf("%d %s * * *", d.minute, sourceScheduleList(d.hours, 24))
	case scheduleWeekly:
		return fmt.Sprintf("%d %d * * %s", d.minute, d.hour, sourceScheduleList(d.weekdays, 7))
	case scheduleMonthly:
		return fmt.Sprintf("%d %d %s * *", d.minute, d.hour, sourceScheduleList(d.days, 32))
	}
	return ""
}

func sourceScheduleList(selected uint64, limit int) string {
	var values []string
	for value := range limit {
		if selected&(1<<value) != 0 {
			values = append(values, strconv.Itoa(value))
		}
	}
	return strings.Join(values, ",")
}

func sourceScheduleFields(c *ui.Context, expression *string, byField *bool) {
	schedule := splitSourceSchedule(*expression)
	parsed, _ := cron.ParseStandard(schedule.body)
	draft := sourceScheduleControls(schedule.body, parsed)
	if *byField || schedule.zonePrefix != "" {
		draft.mode = scheduleCustom
	}
	if schedule.isElapsed() {
		draft.mode = scheduleElapsed
	}
	labels := []string{tr("Minute interval"), tr("Hour interval"), tr("At selected hours"), tr("Every week"), tr("Every month"), tr("Cron fields"), tr("Elapsed interval")}
	mode := labels[draft.mode]
	ui.Field(c, tr("Fetch schedule"), func() {
		if ui.Select(c, &mode, labels).MinWidth(0).Width(190).Changed() {
			draft.mode = sourceScheduleMode(typeIdxFor(mode, labels))
			*byField = draft.mode == scheduleCustom
			switch draft.mode {
			case scheduleCustom:
				if _, ok := parsed.(*cron.SpecSchedule); !ok {
					schedule.body = defaultSourceSchedule
				}
			case scheduleElapsed:
				schedule.body = "@every 1h"
			default:
				draft.interval = 1
				schedule.body = draft.expression()
			}
			*expression = schedule.expression()
		}
	})
	if draft.mode < scheduleCustom && schedule.zonePrefix == "" {
		draft.renderFields(c, expression)
	}
	field := ui.Field(c, tr("Cron expression"), func() {
		ui.TextInput(c, expression).Placeholder(defaultSourceSchedule).Font("monospace").MaxWidth(420)
	})
	if _, err := parseSourceSchedule(*expression); err != nil {
		field.Error(tr("Enter a valid Cron expression."))
	}
	// Re-read the draft after the text input consumes the current edit.
	schedule = splitSourceSchedule(*expression)
	if schedule.isElapsed() {
		schedule.renderElapsed(c, expression)
	} else if spec, err := cron.ParseStandard(schedule.body); err == nil {
		if calendar, ok := spec.(*cron.SpecSchedule); ok && (*byField || schedule.zonePrefix != "" || sourceScheduleControls(schedule.body, calendar).mode == scheduleCustom) {
			if schedule.renderCalendar(c, expression, calendar) {
				*byField = true
			}
		}
	}
}

func (d sourceScheduleDraft) renderFields(c *ui.Context, expression *string) {
	changed := false
	switch d.mode {
	case scheduleByMinute:
		field := ui.Field(c, tr("Every N minutes"), func() {
			changed = sourceScheduleNumber(c, &d.interval, 1, 59, false, tr("Every N minutes"))
		})
		if 60%d.interval != 0 {
			field.Description(tr("The interval starts again at the top of each hour."))
		}
	case scheduleByHour:
		field := ui.Field(c, tr("Every N hours"), func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				changed = sourceScheduleNumber(c, &d.interval, 1, 23, false, tr("Every N hours"))
				ui.Text(c, tr("At minute")).FontSize(12).TextColor(textSoft(c))
				changed = sourceScheduleNumber(c, &d.minute, 0, 59, true, tr("At minute")) || changed
			})
		})
		if 24%d.interval != 0 {
			field.Description(tr("The interval starts again at midnight."))
		}
	case scheduleAtHours:
		ui.Field(c, tr("Hours (multiple)"), func() {
			ui.Grid(c).Columns(8).MaxWidth(416).Gap(4).Children(func() {
				for hour := range 24 {
					if sourceScheduleChoice(c, &d.hours, hour, fmt.Sprintf("%02d", hour)) {
						changed = true
					}
				}
			})
		})
		ui.Field(c, tr("At minute"), func() {
			changed = sourceScheduleNumber(c, &d.minute, 0, 59, true, tr("At minute")) || changed
		})
	default:
		ui.Field(c, tr("Fetch time"), func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				changed = sourceScheduleNumber(c, &d.hour, 0, 23, true, tr("Hour"))
				ui.Text(c, ":")
				changed = sourceScheduleNumber(c, &d.minute, 0, 59, true, tr("Minute")) || changed
			})
		})
	}
	switch d.mode {
	case scheduleWeekly:
		ui.Field(c, tr("Weekdays"), func() {
			ui.Row(c).Gap(8).Wrap().Children(func() {
				labels := []string{tr("Mon"), tr("Tue"), tr("Wed"), tr("Thu"), tr("Fri"), tr("Sat"), tr("Sun")}
				for i, label := range labels {
					if sourceScheduleChoice(c, &d.weekdays, (i+1)%7, label) {
						changed = true
					}
				}
			})
		})
	case scheduleMonthly:
		changed = sourceScheduleFieldPicker(c, tr("Day of month"), &d.days, 1, 31, 0, nil) || changed
	}
	if changed {
		*expression = d.expression()
	}
}

func sourceScheduleChoice(c *ui.Context, selected *uint64, value int, label string) bool {
	mask := uint64(1) << value
	checked := *selected&mask != 0
	box := ui.Checkbox(c, &checked, label).Disabled(*selected == mask)
	if box.Changed() {
		*selected ^= mask
		return true
	}
	return false
}

func sourceScheduleNumber(c *ui.Context, value *int, min, max int, pad bool, label string) bool {
	options := make([]string, max-min+1)
	for i := range options {
		if pad {
			options[i] = fmt.Sprintf("%02d", min+i)
		} else {
			options[i] = strconv.Itoa(min + i)
		}
	}
	selected := options[*value-min]
	if ui.Select(c, &selected, options).MinWidth(0).Width(66).Label(label).Changed() {
		*value = min + typeIdxFor(selected, options)
		return true
	}
	return false
}
