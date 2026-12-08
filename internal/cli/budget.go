package cli

import (
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/playmoweb/kimai-cli/internal/report"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

func (a *app) budgetCommand() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:     "budget [projet]",
		Short:   "Consulter le budget temps et le solde d’un projet pour toute l’équipe",
		Long:    "Indiquez un nom ou un ID, ou utilisez le projet du dépôt. Les saisies facturables terminées de toutes les personnes visibles consomment le budget du projet. Les budgets mensuels couvrent le mois courant. Vérifiez le champ warning si la visibilité de l’équipe est incertaine.",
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
		options, err := a.api.Options(a.ctx, "projects", url.Values{"visible": {"3"}})
		if err != nil {
			return err
		}
		selected, err := a.choose("un projet", value, options, false)
		if err != nil {
			return err
		}
		id = selected.ID
	}
	p, err := a.api.ProjectBudget(a.ctx, id)
	if err != nil {
		return err
	}
	period := "all"
	var begin, end time.Time
	if p.BudgetType == "month" {
		begin, end, err = tracking.Range("month", "", "", a.now)
		if err != nil {
			return err
		}
		period = begin.Format("2006-01")
	}
	usage, err := a.api.ProjectUsage(a.ctx, id, a.user.ID, begin, end)
	if err != nil {
		return err
	}
	b := report.ProjectBudget(p, usage, period)
	return a.emit(b, b.Text())
}
