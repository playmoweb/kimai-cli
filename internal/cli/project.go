package cli

import (
	"fmt"

	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/spf13/cobra"
)

// An unknown project action must fail in scripts. Cobra otherwise treats it
// as a successful help request for a group without a Run function.
func projectGroup(name, summary string) *cobra.Command {
	return &cobra.Command{
		Use: name, Short: summary, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
}

func (a *app) projectCommand() *cobra.Command {
	cmd := projectGroup("project", "Créer et gérer les projets Kimai")
	cmd.Long = "Créez un projet ou désignez un projet existant par son nom exact, son ID ou --current pour le projet du dépôt. Consultez les fiches avec kimai projects."
	cmd.AddCommand(a.projectCreateCommand())
	for _, sub := range []*cobra.Command{
		a.projectEditCommand(), a.projectRateCommand(), a.projectMetaCommand(),
		a.projectCommentCommand(), a.projectTeamCommand(),
	} {
		sub.PersistentFlags().Bool("current", false, "cibler le projet configuré dans ce dépôt Git")
		cmd.AddCommand(sub)
	}
	return cmd
}

func (a *app) projectTarget(cmd *cobra.Command, args []string) (int, error) {
	current, err := cmd.Flags().GetBool("current")
	if err != nil {
		return 0, err
	}
	if current {
		if len(args) != 0 {
			return 0, fmt.Errorf("indiquez le projet une seule fois, par nom, par ID ou avec --current")
		}
		d, _, err := defaults()
		if err != nil {
			return 0, err
		}
		if d.Project == 0 {
			return 0, output.Fail("configuration", "Aucun projet configuré pour ce dépôt.", "Indiquez un projet ou configurez-le avec kimai config project.")
		}
		return d.Project, nil
	}
	if len(args) != 1 {
		return 0, fmt.Errorf("indiquez un nom exact, un ID ou --current pour le projet du dépôt")
	}
	return a.projectID(args[0], true)
}
