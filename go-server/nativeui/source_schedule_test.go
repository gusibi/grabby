package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSourceScheduleRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		input, output string
		mode          sourceScheduleMode
	}{
		{"", defaultSourceSchedule, scheduleByHour},
		{"0 * * */1 *", defaultSourceSchedule, scheduleByHour},
		{"*/7 * * * *", "*/7 * * * *", scheduleByMinute},
		{"15 */4 * * *", "15 */4 * * *", scheduleByHour},
		{"0 8 */1 * *", "0 8 * * *", scheduleAtHours},
		{"0 12,15,16 * * *", "0 12,15,16 * * *", scheduleAtHours},
		{"20 0,6,12,18 * * *", "20 0,6,12,18 * * *", scheduleAtHours},
		{"30 12,15-17 * * *", "30 12,15,16,17 * * *", scheduleAtHours},
		{"30 9 * * MON-FRI", "30 9 * * 1,2,3,4,5", scheduleWeekly},
		{"0 8 31 * *", "0 8 31 * *", scheduleMonthly},
		{"30 8 1,15,28 * *", "30 8 1,15,28 * *", scheduleMonthly},
		{"@daily", "0 0 * * *", scheduleAtHours},
		{"@every 3h", "", scheduleCustom},
		{"CRON_TZ=UTC 0 9 * * *", "", scheduleCustom},
		{"10 8 1 * MON", "", scheduleCustom},
		{"10 8 * JAN *", "", scheduleCustom},
	} {
		t.Run(tc.input, func(t *testing.T) {
			parsed, err := parseSourceSchedule(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			draft := sourceScheduleControls(tc.input, parsed)
			if draft.mode != tc.mode || draft.expression() != tc.output {
				t.Fatalf("got mode %d and expression %q, want %d and %q", draft.mode, draft.expression(), tc.mode, tc.output)
			}
			if draft.mode != scheduleCustom {
				generated, err := parseSourceSchedule(draft.expression())
				if err != nil {
					t.Fatal(err)
				}
				at := time.Date(2026, time.December, 7, 9, 17, 0, 0, time.UTC)
				for range 10 {
					next := parsed.Next(at)
					if got := generated.Next(at); !got.Equal(next) {
						t.Fatalf("next run = %s, want %s", got, next)
					}
					at = next
				}
			}
		})
	}
}

func TestSourceScheduleDialogSync(t *testing.T) {
	a := fixtureApp()
	a.view = "sources"
	a.openSourceDialog(&Source{ID: "example", Name: "Example", Type: "youtube", URL: "https://example.com", Schedule: "0 * * */1 *"})
	tester := ui.NewTester(a.View, 940, 600)
	tester.Frame()

	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	assertSchedule := func(want string) {
		t.Helper()
		field, ok := tester.AccessByRole(ui.RoleTextField, tr("Cron expression"))
		if !ok || field.Value != want || a.sourceEditing.Schedule != want {
			t.Fatalf("Cron field = %q, draft = %q, want %q", field.Value, a.sourceEditing.Schedule, want)
		}
	}
	enterCron := func(value string) {
		t.Helper()
		field, ok := tester.AccessByRole(ui.RoleTextField, tr("Cron expression"))
		if !ok {
			t.Fatal("Cron field is missing")
		}
		tester.ClickAt(ui.Point{X: field.Bounds.X + 10, Y: field.Bounds.Y + field.Bounds.H/2})
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(value)
	}

	assertSchedule("0 * * */1 *")
	click(tr("Hour interval"))
	click(tr("At selected hours"))
	assertSchedule("0 0 * * *")
	clickHour := func(label string) {
		t.Helper()
		hour, ok := tester.AccessByRole(ui.RoleCheckBox, label)
		if !ok {
			t.Fatalf("hour %s is missing", label)
		}
		tester.ClickAt(ui.Point{X: hour.Bounds.X + 8, Y: hour.Bounds.Y + hour.Bounds.H/2})
	}
	clickHour("00")
	assertSchedule("0 0 * * *")
	clickHour("12")
	clickHour("15")
	clickHour("16")
	clickHour("00")
	assertSchedule("0 12,15,16 * * *")

	enterCron("30 0,6,12,18 * * *")
	assertSchedule("30 0,6,12,18 * * *")
	for _, label := range []string{"00", "06", "12", "18"} {
		if hour, ok := tester.AccessByRole(ui.RoleCheckBox, label); !ok || !hour.Checked {
			t.Fatalf("hour %s should be checked", label)
		}
	}
	clickHour("06")
	assertSchedule("30 0,12,18 * * *")
	minute, ok := tester.AccessByRole(ui.RolePopUpButton, tr("At minute"))
	if !ok {
		t.Fatal("minute picker is missing")
	}
	tester.ClickAt(ui.Point{X: minute.Bounds.X + 8, Y: minute.Bounds.Y + minute.Bounds.H/2})
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	assertSchedule("31 0,12,18 * * *")

	enterCron("30 9 * * MON,WED")
	assertSchedule("30 9 * * MON,WED")
	if !tester.HasText(tr("Every week")) {
		t.Fatalf("expected weekday controls, rendered %v", tester.Texts())
	}
	click(tr("Fri"))
	assertSchedule("30 9 * * 1,3,5")

	enterCron("CRON_TZ=UTC")
	if !tester.HasText(tr("Enter a valid Cron expression.")) {
		t.Fatal("invalid expression was not flagged")
	}
	click(tr("Save"))
	if !a.sourceDialogOpen {
		t.Fatal("invalid expression closed the dialog")
	}
}

func TestSourceScheduleCalendarFields(t *testing.T) {
	a := fixtureApp()
	a.view = "sources"
	a.openSourceDialog(&Source{
		ID: "example", Name: "Example", Type: "youtube", URL: "https://example.com",
		Schedule: "30 8 1,15 * *",
	})
	tester := ui.NewTester(a.View, 1180, 950)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	assertSchedule := func(want string) {
		t.Helper()
		field, ok := tester.AccessByRole(ui.RoleTextField, tr("Cron expression"))
		if !ok || field.Value != want || a.sourceEditing.Schedule != want {
			t.Fatalf("Cron field = %q, draft = %q, want %q", field.Value, a.sourceEditing.Schedule, want)
		}
	}
	typeIn := func(label, value string) {
		t.Helper()
		field, ok := tester.AccessByRole(ui.RoleTextField, label)
		if !ok {
			t.Fatalf("%s field is missing", label)
		}
		tester.ClickAt(ui.Point{X: field.Bounds.X + 8, Y: field.Bounds.Y + field.Bounds.H/2})
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(value)
	}
	clickChoice := func(label string) {
		t.Helper()
		choice, ok := tester.AccessByRole(ui.RoleCheckBox, label)
		if !ok {
			t.Fatalf("choice %s is missing", label)
		}
		tester.ClickAt(ui.Point{X: choice.Bounds.X + 8, Y: choice.Bounds.Y + choice.Bounds.H/2})
	}

	click("1, 15  ▾")
	clickChoice("28")
	assertSchedule("30 8 1,15,28 * *")
	click("1, 15, 28  ▾")

	click(tr("Every month"))
	click(tr("Cron fields"))
	assertSchedule("30 8 1,15,28 * *")

	typeIn(tr("Cron expression"), "CRON_TZ=Asia/Shanghai 5,35 12,15,16 1,15 JAN,MAR MON,FRI")
	assertSchedule("CRON_TZ=Asia/Shanghai 5,35 12,15,16 1,15 JAN,MAR MON,FRI")
	zone, ok := tester.AccessByRole(ui.RoleTextField, tr("Time zone"))
	if !ok || zone.Value != "Asia/Shanghai" {
		t.Fatalf("time zone did not sync, got %q", zone.Value)
	}
	if !tester.HasText(tr("Runs when either the day of month or the weekday matches.")) {
		t.Fatal("combined day rule is not displayed")
	}

	click("1, 3  ▾")
	clickChoice("6")
	assertSchedule("CRON_TZ=Asia/Shanghai 5,35 12,15,16 1,15 1,3,6 MON,FRI")
	click("1, 3, 6  ▾")
	typeIn(tr("Time zone"), "UTC")
	assertSchedule("CRON_TZ=UTC 5,35 12,15,16 1,15 1,3,6 MON,FRI")

	typeIn(tr("Cron expression"), "@yearly")
	assertSchedule("@yearly")
	if !tester.HasText(tr("Months")) {
		t.Fatal("yearly alias did not open the calendar editor")
	}

	typeIn(tr("Cron expression"), "@every 90m")
	typeIn(tr("Elapsed duration"), "2h")
	assertSchedule("@every 2h")
}
