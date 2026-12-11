package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func (a *app) projectTeamCommand() *cobra.Command {
	group := projectGroup("team", "Gérer les équipes affectées à un projet")
	group.AddCommand(a.projectTeamAccessCommand(true), a.projectTeamAccessCommand(false))
	return group
}

func (a *app) projectTeamAccessCommand(assign bool) *cobra.Command {
	action, summary := "add", "Affecter une équipe existante au projet"
	detail := "Indiquez l’identifiant d’une équipe existante avec --team."
	if !assign {
		action, summary = "remove", "Retirer une équipe du projet"
		detail = "Le retrait de l’équipe exige une confirmation ou --yes."
	}
	var teamID int
	cmd := &cobra.Command{
		Use: action + " [projet]", Short: summary, Long: detail,
		Example: "  kimai project team " + action + " 42 --team 8", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if teamID <= 0 {
				return fmt.Errorf("--team attend un identifiant positif")
			}
			id, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			if !assign {
				if err := a.confirm(fmt.Sprintf("Retirer l’équipe #%d du projet #%d ?", teamID, id)); err != nil {
					return err
				}
			}
			result, err := a.api.SetProjectTeamAccess(a.ctx, id, teamID, assign)
			if err != nil {
				return err
			}
			if assign {
				return a.emit(result, fmt.Sprintf("Équipe #%d affectée au projet #%d.", teamID, id))
			}
			return a.emit(result, fmt.Sprintf("Équipe #%d retirée du projet #%d.", teamID, id))
		}),
	}
	cmd.Flags().IntVar(&teamID, "team", 0, "identifiant de l’équipe")
	_ = cmd.MarkFlagRequired("team")
	if !assign {
		a.yesFlag(cmd)
	}
	return cmd
}
