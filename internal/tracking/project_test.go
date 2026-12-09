package tracking

import (
	"testing"
	"time"
)

func TestProjectCalendarDays(t *testing.T) {
	loc := zone(t, "Europe/Paris")
	for _, tc := range []struct {
		now, end, label string
		days            int
	}{
		{"2026-03-29", "2026-03-30", "Dans 1 j", 1},
		{"2026-10-25", "2026-10-26", "Dans 1 j", 1},
		{"2026-12-09", "2026-12-08", "Dépassée de 1 j", -1},
		{"2026-12-09", "2026-12-09T23:59:59-08:00", "Aujourd’hui", 0},
		{"2026-12-09", "2026-12-24T00:00:00+1100", "Dans 15 j", 15},
		{"2026-12-09", "2026-11-30", "Dépassée de 9 j", -9},
		{"2024-02-28", "2024-03-01", "Dans 2 j", 2},
	} {
		now, err := time.ParseInLocation(time.DateTime, tc.now+" 00:30:00", loc)
		if err != nil {
			t.Fatal(err)
		}
		d := NewProjectDates("", tc.end, now)
		start, _, label := d.TextFields()
		if start != "—" || d.Unavailable || d.End == nil || *d.End != tc.end[:10] || d.DaysRemaining == nil || *d.DaysRemaining != tc.days || label != tc.label {
			t.Errorf("%+v => %s", tc, d.Label())
		}
	}
}

func TestProjectBounds(t *testing.T) {
	day := time.Date(2026, 12, 9, 23, 55, 0, 0, zone(t, "Europe/Paris"))
	for _, tc := range []struct {
		start, end string
		ok         bool
	}{
		{"", "", true},
		{"2026-12-09", "2026-12-09", true},
		{"2026-12-09", "", true},
		{"2026-12-10", "", false},
		{"", "2026-12-08", false},
		{"", "2026-12-09", true},
		{"2026-02-29", "", false},
	} {
		d := NewProjectDates(tc.start, tc.end, day)
		if d.Contains(day) != tc.ok || tc.end == "" && d.DaysRemaining != nil {
			t.Errorf("unexpected project eligibility: %+v -> %s", tc, d.Label())
		}
	}
	partial := NewProjectDates("bad-date", "2026-12-09", day)
	if !partial.Unavailable || partial.Label() != "Indisponible → 09/12/2026 · Aujourd’hui" {
		t.Errorf("partial dates: %s", partial.Label())
	}
}
