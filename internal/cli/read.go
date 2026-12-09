package cli

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/report"
	"github.com/playmoweb/kimai-cli/internal/tracking"
	"github.com/spf13/cobra"
)

type filters struct {
	from, to, period, project, client, activity string
	tags, groups                                []string
	allUsers                                    bool
}

func (a *app) registerRead(root *cobra.Command) {
	root.AddCommand(&cobra.Command{Use: "status", Short: "Afficher les chronomètres actifs", Args: cobra.NoArgs, RunE: a.online(func(*cobra.Command, []string) error {
		entries, err := a.active()
		if err != nil {
			return err
		}
		return a.emit(entries, activeText(entries))
	})})
	for _, spec := range []struct{ name, desc string }{
		{"list", "Rechercher des saisies personnelles"}, {"today", "Consulter les créneaux du jour"}, {"week", "Afficher la semaine par projet et par jour"}, {"month", "Afficher le bilan du mois par projet"}, {"report", "Analyser les durées et la part facturable"},
	} {
		var f filters
		cmd := &cobra.Command{Use: spec.name, Short: spec.desc, Args: cobra.NoArgs, RunE: a.online(func(cmd *cobra.Command, _ []string) error { return a.read(cmd.Name(), f) })}
		flags := cmd.Flags()
		flags.StringVar(&f.client, "client", "", "client (nom ou ID)")
		flags.StringVar(&f.project, "project", "", "projet (nom ou ID)")
		flags.StringVar(&f.activity, "activity", "", "activité (nom ou ID)")
		flags.StringSliceVar(&f.tags, "tag", nil, "tags à filtrer, séparés par des virgules")
		if spec.name == "list" || spec.name == "report" {
			flags.StringVar(&f.from, "from", "", "premier jour inclus (AAAA-MM-JJ)")
			flags.StringVar(&f.to, "to", "", "dernier jour inclus (AAAA-MM-JJ)")
			flags.StringVar(&f.period, "period", "", "today, yesterday, week, last-week, month ou last-month")
			cmd.Long = spec.desc + ". Utilisez soit --period, soit --from et/ou --to."
			cmd.Example = "  kimai " + spec.name + " --period week --project Atlas"
		} else {
			f.period = spec.name
		}
		if spec.name == "report" {
			flags.BoolVar(&f.allUsers, "all-users", false, "inclure toutes les personnes visibles sur les projets accessibles")
			flags.StringSliceVar(&f.groups, "group-by", nil, "combiner day,week,month,client,project,activity,tag,billable et user (avec --all-users)")
			flags.BoolVar(&a.csv, "csv", false, "exporter en CSV sur la sortie standard")
			cmd.Long += "\nPar défaut, le rapport personnel couvre le mois courant par projet." +
				"\nLe regroupement project inclut les dates du projet et le nombre de jours avant son échéance, calculé par rapport à aujourd’hui même pour une période passée." +
				"\nAvec --all-users, le rapport regroupe les temps terminés par utilisateur, client et projet (user,client,project) et sépare les chronos en cours." +
				"\nAvec --all-users et le regroupement project, « Budget utilisé » rapporte le temps facturable terminé de l’équipe au budget temps du projet, comme kimai budget." +
				"\nLa lecture des temps d’autrui nécessite le droit view_other_timesheet. La visibilité peut être partielle (champ warning)."
			cmd.Example = "  kimai report --period month --group-by client,project --csv\n  kimai report --period week --all-users --group-by user,client,project"
		}
		root.AddCommand(cmd)
	}
}

// Reject foreign or unidentified owners even when the account can view team data.
func (a *app) personal(items []kimai.Entry, activeOnly bool) ([]kimai.Entry, error) {
	out := make([]kimai.Entry, 0, len(items))
	seen := make(map[int]bool)
	for _, e := range items {
		if e.User.ID == 0 {
			return nil, output.Fail("invalid_response", "Propriétaire de saisie inconnu.", "Vérifiez les droits de lecture du compte.")
		}
		if e.User.ID != a.user.ID || seen[e.ID] || activeOnly && !e.End.IsZero() {
			continue
		}
		seen[e.ID] = true
		e.Localize(a.now)
		out = append(out, e)
	}
	return out, nil
}
func (a *app) active() ([]kimai.Entry, error) {
	items, err := a.api.Active(a.ctx)
	if err != nil {
		return nil, err
	}
	return a.personal(items, true)
}

func (a *app) query(f filters, begin, end time.Time) (url.Values, error) {
	q := url.Values{}
	if !begin.IsZero() {
		q.Set("begin", begin.Format(kimai.LocalTime))
	}
	if !end.IsZero() {
		q.Set("end", end.Format(kimai.LocalTime))
	}
	for _, t := range f.tags {
		if strings.TrimSpace(t) != "" {
			q.Add("tags[]", strings.TrimSpace(t))
		}
	}
	for _, item := range []struct{ key, resource, label, value string }{
		{"customer", "customers", "un client", f.client}, {"project", "projects", projectKind, f.project}, {"activity", "activities", "une activité", f.activity},
	} {
		if item.value == "" {
			continue
		}
		if id, err := idArg(item.value); err == nil {
			q.Set(item.key, strconv.Itoa(id))
			continue
		}
		filter := url.Values{"visible": {"3"}}
		if item.key == "project" {
			filter.Set("ignoreDates", "1")
			if q.Has("customer") {
				filter.Set("customer", q.Get("customer"))
			}
		}
		if item.key == "activity" && q.Has("project") {
			filter.Set("project", q.Get("project"))
		}
		choices, err := a.api.Options(a.ctx, item.resource, filter)
		if err != nil {
			return nil, err
		}
		o, err := a.choose(item.label, item.value, choices, false)
		if err != nil {
			return nil, err
		}
		q.Set(item.key, strconv.Itoa(o.ID))
	}
	return q, nil
}

// Kimai may ignore an unknown numeric filter. Enforce it on the response too.
func matches(e kimai.Entry, q url.Values) bool {
	for key, id := range map[string]int{"customer": e.Customer.ID, "project": e.Project.ID, "activity": e.Activity.ID} {
		if q.Has(key) && q.Get(key) != strconv.Itoa(id) {
			return false
		}
	}
	if tags := q["tags[]"]; len(tags) > 0 {
		for _, requested := range tags {
			for _, tag := range e.Tags {
				if strings.EqualFold(tag, requested) {
					return true
				}
			}
		}
		return false
	}
	return true
}

func (a *app) read(name string, f filters) error {
	if name == "report" && f.period == "" && f.from == "" && f.to == "" {
		f.period = "month"
	}
	if f.allUsers && len(f.groups) == 0 {
		f.groups = []string{"user", "client", "project"}
	}
	groups, err := report.NormalizeGroups(f.groups)
	if err != nil {
		return err
	}
	if !f.allUsers && slices.Contains(groups, "user") {
		return fmt.Errorf("le regroupement user nécessite --all-users")
	}
	begin, end, err := tracking.Range(f.period, f.from, f.to, a.now)
	if err != nil {
		return err
	}
	q, err := a.query(f, begin, end)
	if err != nil {
		return err
	}
	var entries []kimai.Entry
	if f.allUsers {
		entries, err = a.api.TeamEntries(a.ctx, q)
	} else {
		if name != "list" {
			q.Set("active", "0")
		}
		entries, err = a.api.List(a.ctx, q)
		if err == nil {
			entries, err = a.personal(entries, false)
		}
	}
	if err != nil {
		return err
	}
	selected := entries[:0]
	for _, e := range entries {
		if !matches(e, q) || !begin.IsZero() && e.Begin.Before(begin) || !end.IsZero() && e.Begin.After(end) {
			continue
		}
		if f.allUsers || name == "list" || !e.End.IsZero() {
			selected = append(selected, e)
		}
	}
	if name == "list" {
		return a.emit(selected, entryTable(selected))
	}
	if f.allUsers {
		r, err := report.BuildTeam(selected, groups, a.user.ID, a.now)
		if err != nil {
			return err
		}
		if err := a.addTeamProjects(&r, selected); err != nil {
			return err
		}
		if a.csv {
			return r.CSV(a.out)
		}
		return a.emit(r, r.Text())
	}
	r, err := report.Build(selected, groups, a.now.Location())
	if err != nil {
		return err
	}
	var dates map[int]*tracking.ProjectDates
	if name != "today" && slices.Contains(groups, "project") {
		dates = a.personalProjectDates(&r, selected)
	}
	if name == "report" {
		if a.csv {
			return r.CSV(a.out)
		}
		return a.emit(r, r.Text())
	}
	active, err := a.active()
	if err != nil {
		return err
	}
	running := make([]kimai.Entry, 0, len(active))
	for _, e := range active {
		if matches(e, q) {
			running = append(running, e)
		}
	}
	heading := fmt.Sprintf("%s → %s\n", begin.Format(time.DateOnly), end.Format(time.DateOnly))
	suffix := ""
	if len(running) > 0 {
		suffix = "\n\nEn cours · hors total\n" + activeText(running)
	}
	if name == "today" {
		data := map[string]any{"entries": selected, "active": running, "total_seconds": r.Total.DurationSeconds}
		return a.emit(data, heading+entryTable(selected)+"\nTotal enregistré : "+output.Duration(int(r.Total.DurationSeconds))+suffix)
	}
	text := r.Text()
	if name == "week" {
		text = report.Week(selected, begin, dates)
		if r.ProjectDatesWarning != "" {
			text += "\nAttention — " + r.ProjectDatesWarning
		}
	}
	data := map[string]any{"report": r, "active": running, "begin": begin, "end": end}
	if name == "week" {
		daily, err := report.Build(selected, []string{"project", "day"}, a.now.Location())
		if err != nil {
			return err
		}
		for i := range daily.Rows {
			daily.Rows[i].ProjectDates = dates[daily.Rows[i].IDs["project"]]
		}
		data["daily"] = daily.Rows
	}
	return a.emit(data, heading+text+suffix)
}

func label(e kimai.Entry) string {
	return fmt.Sprintf("#%d · %s · %s", e.ID, output.Clean(e.Project.String()), output.Clean(e.Activity.String()))
}
func activeText(items []kimai.Entry) string {
	if len(items) == 0 {
		return "Aucun chronomètre actif."
	}
	lines := make([]string, 0, len(items))
	for _, e := range items {
		d := ""
		if e.Elapsed != nil {
			d = output.Duration(*e.Elapsed)
		}
		line := fmt.Sprintf("%s · depuis %s (%s)", label(e), e.Begin.Format("02/01 15:04"), d)
		if e.Description != "" {
			line += "\n  " + output.Clean(e.Description)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
func entryTable(items []kimai.Entry) string {
	if len(items) == 0 {
		return "Aucune saisie."
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tDébut\tFin\tProjet\tActivité\tDurée\tDescription")
	for _, e := range items {
		end, duration := "en cours", "—"
		if !e.End.IsZero() {
			end = e.End.Format("15:04")
			if e.End.YearDay() != e.Begin.YearDay() || e.End.Year() != e.Begin.Year() {
				end = e.End.Format("02/01 15:04")
			}
			duration = output.Duration(e.Duration)
		}
		fmt.Fprintf(w, "#%d\t%s\t%s\t%s\t%s\t%s\t%s\n", e.ID, e.Begin.Format("2006-01-02 15:04"), end, output.Clean(e.Project.String()), output.Clean(e.Activity.String()), duration, output.Clean(e.Description))
	}
	_ = w.Flush()
	return strings.TrimSpace(b.String())
}
