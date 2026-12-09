package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/report"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

func (a *app) budgetCommand() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:     "budget [projet]",
		Short:   "Consulter le budget temps et le solde d’un projet pour toute l’équipe",
		Long:    "Indiquez un nom ou un ID, ou utilisez le projet du dépôt. Les saisies facturables terminées de toutes les personnes visibles consomment le budget du projet. Les dates du projet et le décompte relatif à aujourd’hui sont indépendants du budget. Les budgets mensuels couvrent le mois courant. Vérifiez le champ warning si la visibilité de l’équipe est incertaine.",
		Example: "  kimai budget Atlas\n  kimai budget --project 42 --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				if cmd.Flags().Changed("project") {
					return fmt.Errorf("indiquez le projet une seule fois")
				}
				project = args[0]
			}
			return a.showBudget(project)
		}),
	}
	cmd.Flags().StringVar(&project, "project", "", "nom ou identifiant du projet")
	return cmd
}

func (a *app) showBudget(value string) error {
	if value == "" {
		d, _, err := defaults()
		if err != nil {
			return err
		}
		if d.Project > 0 {
			value = strconv.Itoa(d.Project)
		}
	}
	id, err := idArg(value)
	if err != nil {
		// Include archived projects when looking up a historical budget.
		options, err := a.listProjects(true)
		if err != nil {
			return err
		}
		selected, err := a.choose(projectKind, value, options, false)
		if err != nil {
			return err
		}
		id = selected.ID
	}
	p, err := a.api.ProjectBudget(a.ctx, id)
	if err != nil {
		return err
	}
	b, err := a.projectBudget(p)
	if err != nil {
		return err
	}
	b.ProjectDates = tracking.NewProjectDates(p.Start, p.End, a.now)
	if b.ProjectDates.Unavailable {
		b.Warning = strings.TrimSpace(b.Warning + fmt.Sprintf(" Dates indisponibles pour le projet #%d.", p.ID))
	}
	return a.emit(b, b.Text())
}

// Budget consumption always covers the project's own period and all activities.
func (a *app) projectBudget(p kimai.ProjectBudget) (report.Budget, error) {
	period := "all"
	var begin, end time.Time
	if p.BudgetType == "month" {
		var err error
		begin, end, err = tracking.Range("month", "", "", a.now)
		if err != nil {
			return report.Budget{}, err
		}
		period = begin.Format("2006-01")
	}
	usage, err := a.api.ProjectUsage(a.ctx, p.ID, a.user.ID, begin, end)
	if err != nil {
		return report.Budget{}, err
	}
	return report.ProjectBudget(p, usage, period), nil
}

// A project can appear under many users and tags. Read its budget only once.
func (a *app) addTeamProjects(r *report.TeamReport, entries []kimai.Entry) error {
	if !slices.Contains(r.Groups, "project") {
		return nil
	}
	dates := a.expandedDates(entries)
	budgets := make(map[int]*report.BudgetUsage)
	var unavailable []string
	for i := range r.Rows {
		row := &r.Rows[i]
		id := row.IDs["project"]
		if id == 0 {
			continue
		}
		if cached, ok := budgets[id]; ok {
			row.BudgetUsage = cached
			continue
		}
		row.BudgetUsage = &report.BudgetUsage{}
		budgets[id] = row.BudgetUsage
		p, err := a.api.ProjectBudget(a.ctx, id)
		// A readable project can have a hidden budget. Conversely, an expanded
		// entry may still supply dates when the project lookup is denied.
		if p.ID == id && (dates[id] == nil || dates[id].Unavailable || p.Start != "" || p.End != "") {
			dates[id] = tracking.NewProjectDates(p.Start, p.End, a.now)
		} else if dates[id] == nil {
			dates[id] = &tracking.ProjectDates{Unavailable: true}
		}
		if err != nil {
			switch output.AsError(err).Code {
			case "forbidden", "not_found", "network", "rate_limited", "api_error":
				unavailable = append(unavailable, "#"+strconv.Itoa(id))
				continue
			default:
				return err
			}
		}
		if *p.TimeBudget == 0 {
			continue
		}
		b, err := a.projectBudget(p)
		if err != nil {
			return err
		}
		row.BudgetUsedPercent = b.ConsumedPercent
		row.BudgetPeriod = b.Period
	}
	if warning := attachProjectDates(r.Rows, dates); warning != "" {
		r.Warning += " " + warning
	}
	if len(unavailable) > 0 {
		r.Warning += " Budget temps inaccessible pour " + strings.Join(unavailable, ", ") + "."
	}
	return nil
}
