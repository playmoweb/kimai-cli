package report

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

// TeamReport extends the personal format without publishing timesheet details.
type TeamReport struct {
	Report
	Scope   string  `json:"scope"`
	Warning string  `json:"warning"`
	Active  []Timer `json:"active"`
}

type Timer struct {
	ID      int       `json:"id"`
	User    kimai.Ref `json:"user"`
	Project kimai.Ref `json:"project"`
	Begin   time.Time `json:"begin"`
	Elapsed int       `json:"elapsed_seconds"`
}

func BuildTeam(entries []kimai.Entry, groups []string, account int, now time.Time) (TeamReport, error) {
	r, err := Build(entries, groups, now.Location())
	if err != nil {
		return TeamReport{}, err
	}
	t := TeamReport{Report: r, Scope: "all_visible_users", Active: []Timer{}}
	others := false
	for _, e := range entries {
		others = others || e.User.ID != account
		if e.End.IsZero() {
			e.Localize(now)
			t.Active = append(t.Active, Timer{ID: e.ID, User: e.User, Project: e.Project, Begin: e.Begin, Elapsed: *e.Elapsed})
		}
	}
	// Kimai can silently ignore user=all. Seeing another owner still doesn't
	// establish that the account has access to every team and project.
	t.Warning = "Visibilité potentiellement partielle. Seuls les comptes et projets accessibles sont inclus."
	if !others {
		t.Warning = "Aucune saisie d’un autre compte n’est visible. La couverture de l’équipe est incertaine. Vérifiez le droit view_other_timesheet dans Kimai."
	}
	return t, nil
}

func (t TeamReport) Text() string {
	var out strings.Builder
	withBudget := slices.Contains(t.Groups, "project")
	fmt.Fprintf(&out, "Équipe · Attention — %s\n\n%s\n", t.Warning, t.Report.text(withBudget))
	if withBudget && len(t.Rows) > 0 {
		fmt.Fprintln(&out, "Le taux par projet inclut les heures facturables de toute l’équipe visible sur le mois en cours (budget mensuel) ou sur l’historique complet.")
	}
	if len(t.Active) > 0 {
		fmt.Fprintln(&out, "\nEn cours · hors total")
		for _, a := range t.Active {
			fmt.Fprintf(&out, "#%d · %s · %s · depuis %s (%s)\n", a.ID, name(a.User.Name, a.User.ID),
				name(a.Project.Name, a.Project.ID), a.Begin.Format("02/01 15:04"), duration(int64(a.Elapsed)))
		}
	}
	return out.String()
}

// CSV always includes a total row, so an empty result still carries its warning.
// Timers have no completed metrics, even when grouped by tag.
func (t TeamReport) CSV(w io.Writer) error {
	groups := slices.Clone(t.Groups)
	for _, g := range []string{"user", "project"} {
		if !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
	}
	out := csv.NewWriter(w)
	header := append([]string{"row_type"}, csvDimensionHeader(groups)...)
	header = append(header, csvMetrics...)
	withProject := slices.Contains(t.Groups, "project")
	if withProject {
		header = append(header, "budget_used_percent")
	}
	header = append(header, "entry_id", "begin", "elapsed_seconds", "scope", "overlapping_tags", "warning")
	if withProject {
		header = append(header, csvProjectDates...)
	}
	if err := out.Write(header); err != nil {
		return err
	}
	write := func(fields []string, dates *tracking.ProjectDates) error {
		if withProject {
			fields = appendProjectDates(fields, dates)
		}
		return out.Write(fields)
	}
	for _, row := range t.Rows {
		fields := append([]string{"group"}, row.csvDimensions(groups)...)
		fields = append(fields, row.Metrics.csvFields()...)
		if withProject {
			fields = append(fields, decimal(row.budgetPercent()))
		}
		if err := write(append(fields, "", "", "", t.Scope, "", ""), row.ProjectDates); err != nil {
			return err
		}
	}
	total := append([]string{"total"}, Row{}.csvDimensions(groups)...)
	total = append(total, t.Total.csvFields()...)
	if withProject {
		total = append(total, "")
	}
	if err := write(append(total, "", "", "", t.Scope, strconv.FormatBool(t.OverlappingTags), t.Warning), nil); err != nil {
		return err
	}
	for _, a := range t.Active {
		row := Row{
			Dimensions: map[string]string{"user": a.User.Name, "project": a.Project.Name},
			IDs:        map[string]int{"user": a.User.ID, "project": a.Project.ID},
		}
		fields := append([]string{"active"}, row.csvDimensions(groups)...)
		fields = append(fields, make([]string, len(csvMetrics))...)
		if withProject {
			fields = append(fields, "")
		}
		if err := write(append(fields, strconv.Itoa(a.ID), a.Begin.Format(time.RFC3339), strconv.Itoa(a.Elapsed), t.Scope, "", ""), nil); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
