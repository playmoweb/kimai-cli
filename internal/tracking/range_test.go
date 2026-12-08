package tracking

import (
	"testing"
	"time"
)

func TestRange(t *testing.T) {
	loc := zone(t, "Europe/Paris")
	now := time.Date(2027, 1, 1, 0, 5, 0, 0, loc)
	for _, tc := range []struct {
		period, from, to, first, last string
	}{
		{"today", "", "", "2027-01-01", "2027-01-01"},
		{"yesterday", "", "", "2026-12-31", "2026-12-31"},
		{"week", "", "", "2026-12-28", "2027-01-03"},
		{"last-week", "", "", "2026-12-21", "2026-12-27"},
		{"month", "", "", "2027-01-01", "2027-01-31"},
		{"last-month", "", "", "2026-12-01", "2026-12-31"},
		{"", "2024-02-29", "2024-03-01", "2024-02-29", "2024-03-01"},
		{"", "yesterday", "today", "2026-12-31", "2027-01-01"},
		{"", "2026-12-08", "", "2026-12-08", ""},
		{"", "", "2027-01-02", "", "2027-01-02"},
		{"", "", "", "", ""},
	} {
		a, b, err := Range(tc.period, tc.from, tc.to, now)
		if err != nil {
			t.Error(tc, err)
			continue
		}
		if (tc.first == "") != a.IsZero() || tc.first != "" && (a.Format(time.DateTime) != tc.first+" 00:00:00" || a.Location() != loc) {
			t.Errorf("%v: invalid first %v", tc, a)
		}
		if (tc.last == "") != b.IsZero() || tc.last != "" && (b.Format(time.DateTime) != tc.last+" 23:59:59" || b.Location() != loc) {
			t.Errorf("%v: invalid last %v", tc, b)
		}
	}
	for _, tc := range [][3]string{{"month", "today", ""}, {"week", "", "today"}, {"other", "", ""}, {"", "2026-02-29", ""}, {"", "", "garbage"}, {"", "today", "yesterday"}} {
		if _, _, err := Range(tc[0], tc[1], tc[2], now); err == nil {
			t.Error("accepted", tc)
		}
	}
}

func TestRangeCalendar(t *testing.T) {
	loc := zone(t, "Europe/Paris")
	for _, tc := range []struct {
		period, day string
		hours       int
	}{
		{"today", "2026-03-29", 23},
		{"today", "2026-10-25", 25},
		{"week", "2026-03-29", 167},
		{"week", "2026-10-19", 169},
		{"last-month", "2024-03-31", 29 * 24},
		{"month", "2026-02-28", 28 * 24},
	} {
		now, err := time.ParseInLocation(time.DateOnly, tc.day, loc)
		if err != nil {
			t.Fatal(err)
		}
		a, b, err := Range(tc.period, "", "", now)
		if err != nil || b.Add(time.Second).Sub(a) != time.Duration(tc.hours)*time.Hour {
			t.Errorf("%+v: %v to %v, %v", tc, a, b, err)
		}
	}
}

func TestRangeRejectsUnrepresentableBounds(t *testing.T) {
	// In Egypt these calendar days begin with a gap or end with a repeated
	// hour. A Kimai filter has no offset to distinguish repeated readings.
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, zone(t, "Africa/Cairo"))
	for _, tc := range [][2]string{{"2026-04-24", ""}, {"", "2026-10-29"}, {"0001-01-01", ""}} {
		if _, _, err := Range("", tc[0], tc[1], now); err == nil {
			t.Errorf("accepted unrepresentable bound %v", tc)
		}
	}
}
