package report

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

func duration(s int64) string {
	if s%60 != 0 {
		return fmt.Sprintf("%dh%02dm%02ds", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%dh%02d", s/3600, s/60%60)
}

func seconds(v *int64) string {
	if v == nil {
		return "—"
	}
	return duration(*v)
}

func decimal(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func percent(v *float64) string {
	if v == nil {
		return "—"
	}
	n := math.Round(*v*100) / 100
	return strings.Replace(decimal(&n), ".", ",", 1) + " %"
}

func name(s string, id int) string {
	if id != 0 {
		if s == "" {
			return fmt.Sprintf("#%d", id)
		}
		return fmt.Sprintf("%s (#%d)", output.Clean(s), id)
	}
	if s == "" {
		return "—"
	}
	return output.Clean(s)
}

func (r Row) display(g string) string {
	v := r.Dimensions[g]
	if g == "tag" && v == "" {
		return "Sans tag"
	}
	if g == "billable" {
		switch v {
		case "true":
			return "Oui"
		case "false":
			return "Non"
		default:
			return "Inconnu"
		}
	}
	return name(v, r.IDs[g])
}

func (m Metrics) fields() []string {
	avg := "—"
	if m.AverageSeconds != nil {
		avg = duration(int64(math.Round(*m.AverageSeconds)))
	}
	return []string{
		strconv.Itoa(m.Count), duration(m.DurationSeconds), avg, percent(m.SharePercent),
		seconds(m.BillableSeconds), seconds(m.NonBillableSeconds), percent(m.BillablePercent),
	}
}

func (r Report) Text() string {
	text := r.text(false)
	if r.ProjectDatesWarning != "" {
		text += "\nAttention — " + r.ProjectDatesWarning
	}
	return text
}

const projectDatesHeader = "Début projet\tFin projet\tÉchéance"

func projectDatesText(d *tracking.ProjectDates) string {
	if d == nil {
		d = &tracking.ProjectDates{}
	}
	start, end, countdown := d.TextFields()
	return start + "\t" + end + "\t" + countdown
}

func (r Report) text(withBudget bool) string {
	var buf strings.Builder
	t := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	header := make([]string, len(r.Groups))
	for i, g := range r.Groups {
		header[i] = labels[g]
	}
	header = append(header, "Saisies", "Durée", "Moyenne", "Part", "Temps fact.", "Non fact.", "Taux fact.")
	if withBudget {
		header = append(header, "Budget utilisé")
	}
	withDates := slices.Contains(r.Groups, "project")
	if withDates {
		header = append(header, projectDatesHeader)
	}
	fmt.Fprintln(t, strings.Join(header, "\t"))
	for _, row := range r.Rows {
		for _, g := range r.Groups {
			fmt.Fprintf(t, "%s\t", row.display(g))
		}
		fields := row.fields()
		if withBudget {
			fields = append(fields, percent(row.budgetPercent()))
		}
		if withDates {
			fields = append(fields, projectDatesText(row.ProjectDates))
		}
		fmt.Fprintln(t, strings.Join(fields, "\t"))
	}
	fmt.Fprintln(t, "Total"+strings.Repeat("\t", len(r.Groups))+strings.Join(r.Total.fields(), "\t"))
	t.Flush()
	if r.OverlappingTags {
		buf.WriteString("Des saisies portent plusieurs tags. Les sous-totaux se recoupent, le total compte chaque saisie une seule fois.\n")
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// csvSafe prevents untrusted entity and tag names from becoming formulas
// when a CSV reader interprets its input as a spreadsheet.
func csvSafe(value string) string {
	s := strings.TrimLeftFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff' })
	if strings.IndexAny(s, "=+-@＝＋－＠") == 0 {
		return "'" + value
	}
	return value
}

func intField(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

func isRef(g string) bool { return g == "user" || g == "client" || g == "project" || g == "activity" }

func csvDimensionHeader(groups []string) []string {
	var header []string
	for _, g := range groups {
		if isRef(g) {
			header = append(header, g+"_id")
		}
		header = append(header, g)
	}
	return header
}

func (row Row) csvDimensions(groups []string) []string {
	var fields []string
	for _, g := range groups {
		if isRef(g) {
			id := ""
			if n := row.IDs[g]; n != 0 {
				id = strconv.Itoa(n)
			}
			fields = append(fields, id)
		}
		fields = append(fields, csvSafe(row.Dimensions[g]))
	}
	return fields
}

var csvMetrics = []string{"count", "duration_seconds", "average_seconds", "share_percent", "billable_seconds", "non_billable_seconds", "billable_percent"}

var csvProjectDates = []string{"project_start", "project_end", "project_days_remaining"}

func appendProjectDates(fields []string, d *tracking.ProjectDates) []string {
	var start, end, days string
	if d != nil {
		if d.Start != nil {
			start = *d.Start
		}
		if d.End != nil {
			end = *d.End
		}
		if d.DaysRemaining != nil {
			days = strconv.Itoa(*d.DaysRemaining)
		}
	}
	return append(fields, start, end, days)
}

func (m Metrics) csvFields() []string {
	return []string{
		strconv.Itoa(m.Count), strconv.FormatInt(m.DurationSeconds, 10),
		decimal(m.AverageSeconds), decimal(m.SharePercent),
		intField(m.BillableSeconds), intField(m.NonBillableSeconds), decimal(m.BillablePercent),
	}
}

// CSV emits one row per group. For tag reports the distinct grand total is
// repeated explicitly, since summing group durations can overcount entries.
func (r Report) CSV(w io.Writer) error {
	out := csv.NewWriter(w)
	header := append(csvDimensionHeader(r.Groups), csvMetrics...)
	tags := slices.Contains(r.Groups, "tag")
	if tags {
		header = append(header, "overlapping_tags", "report_duration_seconds", "report_billable_percent")
	}
	withDates := slices.Contains(r.Groups, "project")
	if withDates {
		header = append(header, csvProjectDates...)
		header = append(header, "project_dates_warning")
	}
	if err := out.Write(header); err != nil {
		return err
	}
	for _, row := range r.Rows {
		fields := append(row.csvDimensions(r.Groups), row.Metrics.csvFields()...)
		if tags {
			fields = append(fields, strconv.FormatBool(r.OverlappingTags), strconv.FormatInt(r.Total.DurationSeconds, 10), decimal(r.Total.BillablePercent))
		}
		if withDates {
			fields = appendProjectDates(fields, row.ProjectDates)
			warning := ""
			if row.ProjectDates != nil && row.ProjectDates.Unavailable {
				if id := row.IDs["project"]; id > 0 {
					warning = fmt.Sprintf("Dates indisponibles pour le projet #%d.", id)
				} else {
					warning = "Dates indisponibles pour un projet sans identifiant."
				}
			}
			fields = append(fields, warning)
		}
		if err := out.Write(fields); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// Week displays one row per project, with Monday as the first day. Calendar
// boundaries are local dates, not multiples of 24 hours (DST may intervene).
func Week(entries []kimai.Entry, monday time.Time, dates map[int]*tracking.ProjectDates) string {
	loc := monday.Location()
	start := time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 7)
	type line struct {
		label string
		days  [7]int64
		dates *tracking.ProjectDates
	}
	rows := map[key]*line{}
	var total line
	total.label = "Total"
	completed(entries, func(e kimai.Entry) {
		if e.Begin.Before(start) || !e.Begin.Before(end) {
			return
		}
		k := entryKey([]string{"project"}, e, loc)
		if rows[k] == nil {
			rows[k] = &line{label: name(e.Project.Name, e.Project.ID), dates: dates[e.Project.ID]}
		}
		day := (int(e.Begin.In(loc).Weekday()) + 6) % 7
		rows[k].days[day] += int64(e.Duration)
		total.days[day] += int64(e.Duration)
	})
	sorted := make([]*line, 0, len(rows)+1)
	for _, row := range rows {
		sorted = append(sorted, row)
	}
	slices.SortFunc(sorted, func(a, b *line) int { return cmp.Compare(a.label, b.label) })
	var buf strings.Builder
	t := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "Projet\tLun\tMar\tMer\tJeu\tVen\tSam\tDim\tTotal\t"+projectDatesHeader)
	for _, row := range append(sorted, &total) {
		fmt.Fprint(t, row.label)
		var sum int64
		for _, s := range row.days {
			sum += s
			if s == 0 {
				fmt.Fprint(t, "\t—")
			} else {
				fmt.Fprint(t, "\t"+duration(s))
			}
		}
		fmt.Fprint(t, "\t"+duration(sum))
		if row != &total {
			fmt.Fprint(t, "\t"+projectDatesText(row.dates))
		}
		fmt.Fprintln(t)
	}
	t.Flush()
	return strings.TrimSuffix(buf.String(), "\n")
}
