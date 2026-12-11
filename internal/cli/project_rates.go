package cli

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/spf13/cobra"
)

func (a *app) projectRateCommand() *cobra.Command {
	group := projectGroup("rate", "Gérer les tarifs d’un projet")
	list := &cobra.Command{
		Use: "list [projet]", Short: "Lister les tarifs d’un projet",
		Long:    "Indiquez le projet par nom, par ID ou avec --current. Les montants utilisent la devise du client.",
		Example: "  kimai project rate list Atlas", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			project, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			rates, err := a.api.ProjectRates(a.ctx, project)
			if err != nil {
				return err
			}
			lines := []string{fmt.Sprintf("Tarifs du projet #%d", project)}
			for _, rate := range rates {
				lines = append(lines, projectRateText(rate))
			}
			if len(rates) == 0 {
				lines = append(lines, "Aucun tarif.")
			}
			return a.emit(rates, strings.Join(lines, "\n"))
		}),
	}

	var input kimai.NewProjectRate
	var internalRate float64
	add := &cobra.Command{
		Use: "add [projet]", Short: "Ajouter un tarif horaire ou forfaitaire",
		Long:    "Fournissez --rate dans la devise du client. Sans --user, le tarif est général. Kimai autorise un tarif général et un tarif par utilisateur sur le projet.",
		Example: "  kimai project rate add Atlas --rate 90 --internal-rate 45\n  kimai project rate add --current --rate 350 --fixed --user 7",
		Args:    cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("rate") || input.Rate < 0 || math.IsNaN(input.Rate) || math.IsInf(input.Rate, 0) {
				return fmt.Errorf("indiquez un montant positif ou nul avec --rate")
			}
			if cmd.Flags().Changed("internal-rate") {
				if math.IsNaN(internalRate) || math.IsInf(internalRate, 0) {
					return fmt.Errorf("--internal-rate doit être un montant fini")
				}
				input.InternalRate = &internalRate
			}
			if cmd.Flags().Changed("user") && input.UserID <= 0 {
				return fmt.Errorf("--user doit être un identifiant positif")
			}
			project, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			rate, err := a.api.AddProjectRate(a.ctx, project, input)
			if err != nil {
				return err
			}
			return a.emit(rate, fmt.Sprintf("Tarif ajouté au projet #%d\n%s", project, projectRateText(rate)))
		}),
	}
	add.Flags().Float64Var(&input.Rate, "rate", 0, "montant du tarif (obligatoire)")
	add.Flags().Float64Var(&internalRate, "internal-rate", 0, "coût interne dans la devise du client")
	add.Flags().BoolVar(&input.Fixed, "fixed", false, "appliquer un forfait par saisie")
	add.Flags().IntVar(&input.UserID, "user", 0, "limiter le tarif à cet utilisateur (ID)")

	var rateID int
	remove := &cobra.Command{
		Use: "remove [projet]", Short: "Retirer un tarif du projet",
		Long:    "Indiquez l’identifiant obtenu avec rate list. Sans terminal, confirmez explicitement avec --yes.",
		Example: "  kimai project rate remove Atlas --rate-id 12 --yes", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if rateID <= 0 {
				return fmt.Errorf("indiquez l’identifiant du tarif avec --rate-id")
			}
			project, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			if err := a.confirm(fmt.Sprintf("Supprimer le tarif #%d du projet #%d ?", rateID, project)); err != nil {
				return err
			}
			if err := a.api.RemoveProjectRate(a.ctx, project, rateID); err != nil {
				return err
			}
			return a.emit(map[string]any{"project": project, "id": rateID, "deleted": true}, fmt.Sprintf("Tarif #%d supprimé du projet #%d.", rateID, project))
		}),
	}
	remove.Flags().IntVar(&rateID, "rate-id", 0, "identifiant du tarif à supprimer")
	a.yesFlag(remove)
	group.AddCommand(list, add, remove)
	return group
}

func projectRateText(rate kimai.ProjectRate) string {
	kind := "horaire"
	if *rate.Fixed {
		kind = "forfait par saisie"
	}
	scope := "général"
	if rate.User != nil {
		scope = fmt.Sprintf("utilisateur #%d", rate.User.ID)
	}
	line := fmt.Sprintf("#%d  %s  %s  %s", rate.ID, strconv.FormatFloat(*rate.Rate, 'f', -1, 64), kind, scope)
	if rate.InternalRate != nil {
		line += "  coût interne " + strconv.FormatFloat(*rate.InternalRate, 'f', -1, 64)
	}
	return line
}
