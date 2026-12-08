package tracking

import (
	"errors"
	"fmt"
	"time"
)

func dayOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func parseDay(value string, now time.Time) (time.Time, error) {
	switch value {
	case "", "today":
		return dayOf(now), nil
	case "yesterday":
		return dayOf(now).AddDate(0, 0, -1), nil
	}
	date, err := time.Parse(time.DateOnly, value)
	if err != nil || date.Year() < 1 || date.IsZero() {
		return time.Time{}, fmt.Errorf("date %q invalide, format attendu AAAA-MM-JJ, today ou yesterday", value)
	}
	return date, nil
}

// Range returns inclusive Kimai date-filter bounds in the account timezone.
// An omitted bound stays zero. Weeks begin on Monday, including across years.
func Range(period, from, to string, now time.Time) (time.Time, time.Time, error) {
	if period != "" && (from != "" || to != "") {
		return invalid(errors.New("utilisez --period ou des bornes --from et --to séparées"))
	}
	today := dayOf(now)
	var first, last time.Time
	switch period {
	case "":
		var err error
		if from != "" {
			first, err = parseDay(from, now)
			if err != nil {
				return invalid(fmt.Errorf("--from : %w", err))
			}
		}
		if to != "" {
			last, err = parseDay(to, now)
			if err != nil {
				return invalid(fmt.Errorf("--to : %w", err))
			}
		}
	case "today", "yesterday":
		first, _ = parseDay(period, now)
		last = first
	case "week", "last-week":
		daysSinceMonday := (int(today.Weekday()) + 6) % 7
		first = today.AddDate(0, 0, -daysSinceMonday)
		if period == "last-week" {
			first = first.AddDate(0, 0, -7)
		}
		last = first.AddDate(0, 0, 6)
	case "month", "last-month":
		first = today.AddDate(0, 0, 1-today.Day())
		if period == "last-month" {
			first = first.AddDate(0, -1, 0)
		}
		last = first.AddDate(0, 1, -1)
	default:
		return invalid(fmt.Errorf("période %q inconnue, utilisez today, yesterday, week, last-week, month ou last-month", period))
	}
	if !first.IsZero() && !last.IsZero() && last.Before(first) {
		return invalid(errors.New("la date de fin précède la date de début"))
	}
	var err error
	if !first.IsZero() {
		first, err = localTime(first, "00:00:00", now.Location())
		if err != nil {
			return invalid(err)
		}
	}
	if !last.IsZero() {
		last, err = localTime(last, "23:59:59", now.Location())
		if err != nil {
			return invalid(err)
		}
	}
	return first, last, nil
}
