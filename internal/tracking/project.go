package tracking

import (
	"fmt"
	"time"
)

// ProjectDates describes calendar dates, independently of timesheet hours and
// budget periods. A nil bound is open unless the dates could not be read.
type ProjectDates struct {
	Start         *string `json:"project_start"`
	End           *string `json:"project_end"`
	DaysRemaining *int    `json:"project_days_remaining"`
	Unavailable   bool    `json:"-"`
}

// ParseProjectDay reads a Kimai date or timestamp. Preserve the written calendar day
// even when the timestamp's offset differs from the account's timezone.
func ParseProjectDay(raw string) (*string, time.Time, bool) {
	if raw == "" {
		return nil, time.Time{}, true
	}
	for _, layout := range []string{time.DateOnly, time.RFC3339, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil && t.Year() > 0 {
			return new(t.Format(time.DateOnly)), dayOf(t), true
		}
	}
	return nil, time.Time{}, false
}

func NewProjectDates(start, end string, now time.Time) *ProjectDates {
	first, _, validStart := ParseProjectDay(start)
	last, due, validEnd := ParseProjectDay(end)
	d := &ProjectDates{Start: first, End: last, Unavailable: !validStart || !validEnd}
	if last != nil {
		d.DaysRemaining = new(int((due.Unix() - dayOf(now).Unix()) / 86400))
	}
	return d
}

func (d ProjectDates) Contains(day time.Time) bool {
	date := day.Format(time.DateOnly)
	return !d.Unavailable && (d.Start == nil || *d.Start <= date) && (d.End == nil || *d.End >= date)
}

func (d ProjectDates) TextFields() (start, end, countdown string) {
	missing := "—"
	if d.Unavailable {
		missing = "Indisponible"
	}
	format := func(s *string) string {
		if s == nil {
			return missing
		}
		t, err := time.Parse(time.DateOnly, *s)
		if err != nil {
			return "Indisponible"
		}
		return t.Format("02/01/2006")
	}
	countdown = missing
	if d.DaysRemaining != nil {
		n := *d.DaysRemaining
		switch {
		case n < 0:
			countdown = fmt.Sprintf("Dépassée de %d j", -n)
		case n > 0:
			countdown = fmt.Sprintf("Dans %d j", n)
		default:
			countdown = "Aujourd’hui"
		}
	}
	return format(d.Start), format(d.End), countdown
}

func (d ProjectDates) Label() string {
	start, end, countdown := d.TextFields()
	return start + " → " + end + " · " + countdown
}
