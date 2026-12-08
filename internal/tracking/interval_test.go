package tracking

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestIntervalFormats(t *testing.T) {
	loc := zone(t, "Europe/Paris")
	now := time.Date(2026, 12, 8, 0, 10, 0, 0, loc)
	tests := []struct {
		input       Input
		first, last string
	}{
		{Input{From: "09:00", To: "10:30"}, "2026-12-08 09:00:00", "2026-12-08 10:30:00"},
		{Input{From: "09:00", Duration: "1h30"}, "2026-12-08 09:00:00", "2026-12-08 10:30:00"},
		{Input{Duration: "90m"}, "2026-12-08 09:00:00", "2026-12-08 10:30:00"},
		{Input{Date: "yesterday", Duration: "1h30m"}, "2026-12-07 09:00:00", "2026-12-07 10:30:00"},
		{Input{Date: "today", From: "23:59:59", Duration: "1s"}, "2026-12-08 23:59:59", "2026-12-09 00:00:00"},
		{Input{Date: "2024-02-29", From: "23:00", To: "01:00"}, "2024-02-29 23:00:00", "2024-03-01 01:00:00"},
		{Input{Date: "2026-12-31", From: "23:00:05", Duration: "1.5h"}, "2026-12-31 23:00:05", "2027-01-01 00:30:05"},
		{Input{From: "00:00", To: "00:00:01"}, "2026-12-08 00:00:00", "2026-12-08 00:00:01"},
	}
	for _, tc := range tests {
		a, b, err := tc.input.Interval(now, "09:00:00")
		if err != nil || a.Location() != loc || b.Location() != loc || a.Format(time.DateTime) != tc.first || b.Format(time.DateTime) != tc.last {
			t.Errorf("%+v => %v to %v, %v, want %s to %s", tc.input, a, b, err, tc.first, tc.last)
		}
	}
}

func TestIntervalRefusesInvalidOrIncompleteTimes(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	tests := []Input{
		{}, {To: "10:00"}, {From: "09:00"}, {From: "09:00", To: "10:30", Duration: "90m"},
		{From: "09:00", To: "09:00:00"}, {From: "9:00", To: "10:00"}, {From: "09:60", To: "10:00"},
		{From: "24:00", Duration: "1h"}, {From: "10:00", To: "12:70"}, {From: "10:00", To: "17:10:61"},
		{Duration: "0h"}, {Duration: "-1h"}, {Duration: "1h60"}, {Duration: "300ms"}, {Duration: "144"},
		{Duration: "999999999999999h"}, {Duration: "1h", Date: "2026-02-29"}, {Duration: "1h", Date: "2026-13-01"},
		{From: "23:00", Duration: "2h", Date: "9999-12-31"},
	}
	for _, i := range tests {
		a, b, err := i.Interval(now, "09:00")
		if err == nil || !a.IsZero() || !b.IsZero() {
			t.Errorf("expected no usable times for %+v, got %v, %v, %v", i, a, b, err)
		}
	}
	for _, unknown := range []string{"", "now", "not-a-time"} {
		if _, _, err := (Input{Duration: "1h"}).Interval(now, unknown); err == nil || !strings.Contains(err.Error(), "--from") {
			t.Errorf("missing --from advice for %q: %v", unknown, err)
		}
	}
}

func TestDST(t *testing.T) {
	paris := zone(t, "Europe/Paris")
	now := time.Date(2026, 3, 29, 8, 0, 0, 0, paris)
	for _, i := range []Input{
		{From: "02:30", Duration: "10m"}, // nonexistent
		{From: "01:45", To: "02:30"},
		{Date: "2026-10-25", From: "02:30", Duration: "1h"}, // repeated
		{Date: "2026-10-25", From: "01:30", To: "02:30"},
		{Date: "2026-10-25", From: "01:30", Duration: "1h"},
		{Date: "2026-10-25", From: "01:30", Duration: "2h"},
	} {
		if _, _, err := i.Interval(now, ""); err == nil {
			t.Errorf("accepted skipped or ambiguous local time: %+v", i)
		}
	}
	for _, tc := range []struct {
		input   Input
		elapsed time.Duration
		end     string
	}{
		{Input{From: "01:30", Duration: "1h"}, time.Hour, "03:30:00"},
		{Input{From: "01:30", To: "03:30"}, time.Hour, "03:30:00"},
		{Input{Date: "2026-10-25", From: "01:30", To: "03:30"}, 3 * time.Hour, "03:30:00"},
		{Input{Date: "2026-10-25", From: "03:30", To: "02:30"}, 23 * time.Hour, "02:30:00"},
	} {
		a, b, err := tc.input.Interval(now, "")
		if err != nil || b.Sub(a) != tc.elapsed || b.Format(time.TimeOnly) != tc.end {
			t.Errorf("%+v: %v to %v, %v", tc.input, a, b, err)
		}
	}
	// The fallback in Lord Howe repeats only the last half-hour before 02:00.
	halfHour := zone(t, "Australia/Lord_Howe")
	if _, _, err := (Input{Date: "2026-04-05", From: "01:45", Duration: "1h"}).Interval(now.In(halfHour), ""); err == nil {
		t.Fatal("accepted ambiguous wall time in a zone with a 30-minute transition")
	}
}

func TestEdit(t *testing.T) {
	paris := zone(t, "Europe/Paris")
	start := time.Date(2026, 12, 8, 9, 0, 0, 0, paris)
	end := start.Add(2 * time.Hour)
	z := time.Time{}
	for _, tc := range []struct {
		in                              Input
		existingEnd, wantStart, wantEnd time.Time
	}{
		{Input{}, end, start, end},
		{Input{From: "09:30"}, end, start.Add(30 * time.Minute), end},
		{Input{To: "10:30"}, end, start, start.Add(90 * time.Minute)},
		{Input{Duration: "90m"}, end, start, start.Add(90 * time.Minute)},
		{Input{From: "09:30", Duration: "90m"}, end, start.Add(30 * time.Minute), end},
		{Input{Date: "2026-03-29"}, end, time.Date(2026, 3, 29, 9, 0, 0, 0, paris), time.Date(2026, 3, 29, 11, 0, 0, 0, paris)},
		{Input{Date: "2026-12-10"}, start.Add(19 * time.Hour), start.AddDate(0, 0, 2), start.AddDate(0, 0, 2).Add(19 * time.Hour)},
		{Input{From: "09:30"}, z, start.Add(30 * time.Minute), z},
		{Input{Date: "2026-12-09"}, z, start.AddDate(0, 0, 1), z},
		{Input{To: "10:30"}, z, start, start.Add(90 * time.Minute)},
		{Input{Duration: "30m"}, z, start, start.Add(30 * time.Minute)},
	} {
		a, b, err := tc.in.Edit(start, tc.existingEnd)
		if err != nil || !a.Equal(tc.wantStart) || !b.Equal(tc.wantEnd) {
			t.Errorf("edit %+v (%v): %v, %v, %v; want %v, %v", tc.in, tc.existingEnd, a, b, err, tc.wantStart, tc.wantEnd)
		}
	}
	for _, i := range []Input{
		{From: "12:00"}, {Date: "2023-02-29"}, {To: "tomorrow"}, {Duration: "1h", To: "12:00"}, {Date: "2026-03-29", From: "02:30"},
	} {
		if _, _, err := i.Edit(start, end); err == nil {
			t.Errorf("accepted %+v", i)
		}
	}
	if _, _, err := (Input{From: "09:00"}).Edit(z, end); err == nil {
		t.Error("accepted missing start")
	}
}

func TestEditRejectsMovingEndIntoGap(t *testing.T) {
	start := time.Date(2026, 3, 25, 1, 0, 0, 0, zone(t, "Europe/Paris"))
	if _, _, err := (Input{Date: "2026-03-29"}).Edit(start, start.Add(90*time.Minute)); err == nil {
		t.Error("accepted a moved end in the DST gap")
	}
}
