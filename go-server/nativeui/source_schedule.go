package nativeui

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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

func sourceScheduleFields(expression *string, byField *bool) {
	raw, save := draftSignal(expression)
	set := func(value string) {
		raw.Set(value)
		save()
	}
	popovers := make(map[string]*ui.Signal[bool])
	ui.Dynamic(func() {
		schedule := splitSourceSchedule(raw.Get())
		parsed, _ := cron.ParseStandard(schedule.body)
		draft := sourceScheduleControls(schedule.body, parsed)
		if *byField || schedule.zonePrefix != "" {
			draft.mode = scheduleCustom
		}
		if schedule.isElapsed() {
			draft.mode = scheduleElapsed
		}
		labels := []string{tr("Minute interval"), tr("Hour interval"), tr("At selected hours"), tr("Every week"), tr("Every month"), tr("Cron fields"), tr("Elapsed interval")}
		ui.Field(tr("Fetch schedule"), func() {
			mode := labels[draft.mode]
			selectInput(&mode, labels).Style(s.MinWidth(0), s.Width(190)).OnChange(func() {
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
				set(schedule.expression())
			})
		})
		if draft.mode < scheduleCustom && schedule.zonePrefix == "" {
			draft.renderFields(set, popovers)
		}
		if parsed != nil {
			hint(tr("Next fetch: %s", parsed.Next(time.Now()).Format("2006-01-02 15:04")))
		}
	})
	ui.Field(tr("Cron expression"), func() {
		ui.TextInput(raw).OnChange(save).Placeholder(defaultSourceSchedule).
			Style(s.Font("monospace"), s.MaxWidth(420))
	}).Description(tr("Advanced: edit the raw schedule directly. The controls above stay in sync."))
	ui.Show(func() bool {
		_, err := parseSourceSchedule(raw.Get())
		return err != nil
	}, func() { hint(tr("Enter a valid Cron expression.")) })
	ui.Dynamic(func() {
		schedule := splitSourceSchedule(raw.Get())
		if schedule.isElapsed() {
			schedule.renderElapsed(set)
		} else if spec, err := cron.ParseStandard(schedule.body); err == nil {
			if calendar, ok := spec.(*cron.SpecSchedule); ok && (*byField || schedule.zonePrefix != "" || sourceScheduleControls(schedule.body, calendar).mode == scheduleCustom) {
				schedule.renderCalendar(func(value string) {
					*byField = true
					set(value)
				}, calendar, popovers)
			}
		}
	})
}

func (d sourceScheduleDraft) renderFields(set func(string), popovers map[string]*ui.Signal[bool]) {
	changed := func() { set(d.expression()) }
	switch d.mode {
	case scheduleByMinute:
		field := ui.Field(tr("Every N minutes"), func() {
			sourceScheduleNumber(&d.interval, 1, 59, false, tr("Every N minutes"), changed)
		})
		if 60%d.interval != 0 {
			field.Description(tr("The interval starts again at the top of each hour."))
		}
	case scheduleByHour:
		field := ui.Field(tr("Every N hours"), func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				sourceScheduleNumber(&d.interval, 1, 23, false, tr("Every N hours"), changed)
				ui.Text(tr("At minute")).Style(s.FontSize(12), s.TextColor(textSoft()))
				sourceScheduleNumber(&d.minute, 0, 59, true, tr("At minute"), changed)
			})
		})
		if 24%d.interval != 0 {
			field.Description(tr("The interval starts again at midnight."))
		}
	case scheduleAtHours:
		ui.Field(tr("Hours (multiple)"), func() {
			ui.Box().Style(s.Columns(s.Repeat(8, s.Fr(1))), s.MaxWidth(416), s.Gap(4)).Children(func() {
				for hour := range 24 {
					sourceScheduleChoice(&d.hours, hour, fmt.Sprintf("%02d", hour), changed)
				}
			})
		})
		ui.Field(tr("At minute"), func() {
			sourceScheduleNumber(&d.minute, 0, 59, true, tr("At minute"), changed)
		})
	default:
		ui.Field(tr("Fetch time"), func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				sourceScheduleNumber(&d.hour, 0, 23, true, tr("Hour"), changed)
				ui.Text(":")
				sourceScheduleNumber(&d.minute, 0, 59, true, tr("Minute"), changed)
			})
		})
	}
	switch d.mode {
	case scheduleWeekly:
		ui.Field(tr("Weekdays"), func() {
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				labels := []string{tr("Mon"), tr("Tue"), tr("Wed"), tr("Thu"), tr("Fri"), tr("Sat"), tr("Sun")}
				for i, label := range labels {
					sourceScheduleChoice(&d.weekdays, (i+1)%7, label, changed)
				}
			})
		})
	case scheduleMonthly:
		sourceScheduleFieldPicker(tr("Day of month"), &d.days, 1, 31, 0, nil, popovers, changed)
	}
}

func sourceScheduleChoice(selected *uint64, value int, label string, changed func()) {
	mask := uint64(1) << value
	checked := *selected&mask != 0
	box := checkboxInput(&checked, label).Disabled(*selected == mask)
	box.OnChange(func() {
		*selected ^= mask
		changed()
	})
}

func sourceScheduleNumber(value *int, min, max int, pad bool, label string, changed func()) {
	options := make([]string, max-min+1)
	for i := range options {
		if pad {
			options[i] = fmt.Sprintf("%02d", min+i)
		} else {
			options[i] = strconv.Itoa(min + i)
		}
	}
	selected := options[*value-min]
	selectInput(&selected, options).Style(s.MinWidth(0), s.Width(66)).Label(label).OnChange(func() {
		*value = min + typeIdxFor(selected, options)
		changed()
	})
}
