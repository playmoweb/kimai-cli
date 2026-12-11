// Package tracking resolves Kimai's local wall-clock inputs in the account's
// timezone. Calendar days are represented as UTC midnights while doing date
// arithmetic, so adding a day never assumes that a local day lasts 24 hours.
package tracking

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// Input contains the optional time flags shared by add and edit.
type Input struct {
	Date, From, To, Duration string
}

// Interval resolves a completed entry. The account's clock is only a fallback
// for duration-only entries. Never turn a missing end into a running timer.
func (i Input) Interval(now time.Time, defaultBegin string) (time.Time, time.Time, error) {
	if i.From == "" && i.Duration == "" {
		return invalid(errors.New("indiquez --from et --to ou une durée avec --duration"))
	}
	date, err := parseDay(i.Date, now)
	if err != nil {
		return invalid(err)
	}
	from := i.From
	if from == "" {
		from = defaultBegin
	}
	start, err := localTime(date, from, now.Location())
	if err != nil {
		if i.From == "" {
			return invalid(fmt.Errorf("heure de début par défaut inutilisable, précisez --from (%w)", err))
		}
		return invalid(fmt.Errorf("--from : %w", err))
	}
	return i.finish(start)
}

// Edit keeps unmentioned endpoints. Moving an entry to another date keeps
// its local clock readings and the number of calendar days crossed. A running
// entry stays open unless the caller explicitly supplies --to or --duration.
func (i Input) Edit(start, end time.Time) (time.Time, time.Time, error) {
	if start.IsZero() {
		return invalid(errors.New("la saisie n’a pas d’heure de début"))
	}
	loc := start.Location()
	date := dayOf(start)
	target := date
	if i.Date != "" {
		var err error
		target, err = parseDay(i.Date, time.Now().In(loc))
		if err != nil {
			return invalid(err)
		}
	}
	if i.Date != "" || i.From != "" {
		from := i.From
		if from == "" {
			from = start.Format(time.TimeOnly)
		}
		var err error
		start, err = localTime(target, from, loc)
		if err != nil {
			return invalid(fmt.Errorf("début de la saisie : %w", err))
		}
	}
	if i.To != "" || i.Duration != "" {
		return i.finish(start)
	}
	if end.IsZero() {
		return start, end, nil
	}
	end = end.In(loc)
	if i.Date != "" {
		dayOffset := int((dayOf(end).Unix() - date.Unix()) / 86400)
		var err error
		end, err = localTime(target.AddDate(0, 0, dayOffset), end.Format(time.TimeOnly), loc)
		if err != nil {
			return invalid(fmt.Errorf("fin de la saisie : %w", err))
		}
	}
	if !end.After(start) {
		return invalid(errors.New("la fin doit suivre le début, précisez la nouvelle fin avec --to"))
	}
	return start, end, nil
}

func (i Input) finish(start time.Time) (time.Time, time.Time, error) {
	if (i.To == "") == (i.Duration == "") {
		return invalid(errors.New("indiquez soit --to soit --duration"))
	}
	if i.Duration != "" {
		d, err := ParseDuration(i.Duration)
		if err != nil {
			return invalid(err)
		}
		// Durations represent elapsed seconds, even across a clock change.
		end := start.Add(d)
		if end.Year() > 9999 || ambiguous(end) {
			return invalid(fmt.Errorf("fin de saisie ambiguë ou hors limites (%s), précisez un autre créneau", end.Format(time.DateTime)))
		}
		return start, end, nil
	}
	clock, err := parseClock(i.To)
	if err != nil {
		return invalid(fmt.Errorf("--to : %w", err))
	}
	// Only an explicitly earlier end clock implies an overnight interval.
	// Equal clocks are rejected to avoid accidentally recording a full day.
	date := dayOf(start)
	startClock, endClock := start.Format(time.TimeOnly), clock.Format(time.TimeOnly)
	switch {
	case endClock == startClock:
		return invalid(errors.New("l’heure de fin est identique à l’heure de début"))
	case endClock < startClock:
		date = date.AddDate(0, 0, 1)
	}
	end, err := resolveLocal(date, clock, start.Location())
	if err != nil {
		return invalid(fmt.Errorf("--to : %w", err))
	}
	return start, end, nil
}

var shortDuration = regexp.MustCompile(`^[0-9]+h([0-9]{1,2})$`)

// ParseDuration accepts a positive whole-second duration, including shorthand such as 1h30.
func ParseDuration(s string) (time.Duration, error) {
	// Go already accepts 90m, 1h30m and 1.5h. Also accept French shorthand 1h30.
	if parts := shortDuration.FindStringSubmatch(s); parts != nil {
		minutes, _ := strconv.Atoi(parts[1])
		if minutes >= 60 {
			return 0, errors.New("les minutes après h doivent être comprises entre 0 et 59")
		}
		s += "m"
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 || d%time.Second != 0 {
		return 0, fmt.Errorf("durée %q invalide, indiquez une durée positive en secondes entières (ex. 1h30 ou 90m)", s)
	}
	return d, nil
}

func parseClock(s string) (time.Time, error) {
	layout := "15:04"
	if len(s) == len(time.TimeOnly) {
		layout = time.TimeOnly
	}
	t, err := time.Parse(layout, s)
	if err != nil || t.Format(layout) != s {
		return time.Time{}, fmt.Errorf("heure %q invalide, format attendu HH:MM ou HH:MM:SS", s)
	}
	return t, nil
}

func localTime(day time.Time, value string, loc *time.Location) (time.Time, error) {
	clock, err := parseClock(value)
	if err != nil {
		return time.Time{}, err
	}
	return resolveLocal(day, clock, loc)
}

// Kimai writes local times without UTC offsets. A skipped time would silently
// shift under time.Date and a repeated time could select the wrong instant.
func resolveLocal(day, clock time.Time, loc *time.Location) (time.Time, error) {
	y, m, d := day.Date()
	h, min, s := clock.Clock()
	t := time.Date(y, m, d, h, min, s, 0, loc)
	if y < 1 || y > 9999 || !dayOf(t).Equal(day) || t.Format(time.TimeOnly) != clock.Format(time.TimeOnly) {
		return time.Time{}, fmt.Errorf("heure locale inexistante le %s à %s (%s)", day.Format(time.DateOnly), clock.Format(time.TimeOnly), loc)
	}
	if ambiguous(t) {
		return time.Time{}, fmt.Errorf("heure locale ambiguë le %s à %s (%s)", day.Format(time.DateOnly), clock.Format(time.TimeOnly), loc)
	}
	return t, nil
}

// Test the offsets on both sides of this zone period. Not all transitions
// change the UTC offset by an hour (e.g. Australia/Lord_Howe changes by 30 min).
func ambiguous(t time.Time) bool {
	begin, end := t.ZoneBounds()
	_, offset := t.Zone()
	for _, boundary := range []time.Time{begin, end} {
		if boundary.IsZero() {
			continue
		}
		if boundary.Equal(begin) {
			boundary = begin.Add(-time.Second)
		}
		_, other := boundary.Zone()
		if other != offset && t.Add(time.Duration(offset-other)*time.Second).Format(time.DateTime) == t.Format(time.DateTime) {
			return true
		}
	}
	return false
}

func invalid(err error) (time.Time, time.Time, error) {
	return time.Time{}, time.Time{}, err
}
