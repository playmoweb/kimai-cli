package cli

import (
	"fmt"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/spf13/cobra"
)

func commentText(c kimai.ProjectComment) string {
	pin := ""
	if c.Pinned != nil && *c.Pinned {
		pin = " · épinglé"
	}
	return fmt.Sprintf("#%d%s  %s", c.ID, pin, output.Clean(c.Message))
}

func (a *app) projectCommentCommand() *cobra.Command {
	group := projectGroup("comment", "Gérer les commentaires d’un projet")
	list := &cobra.Command{
		Use: "list [projet]", Short: "Lister les commentaires du projet",
		Long:    "Affichez les commentaires et leurs identifiants dans l’ordre renvoyé par Kimai.",
		Example: "  kimai project comment list 42", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			id, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			comments, err := a.api.ProjectComments(a.ctx, id)
			if err != nil {
				return err
			}
			if len(comments) == 0 {
				return a.emit(comments, "Aucun commentaire.")
			}
			var text strings.Builder
			for _, comment := range comments {
				fmt.Fprintln(&text, commentText(comment))
			}
			return a.emit(comments, text.String())
		}),
	}
	var message string
	var pinned bool
	add := &cobra.Command{
		Use: "add [projet]", Short: "Ajouter un commentaire au projet",
		Long:    "Indiquez le texte avec --message. Ajoutez --pinned pour épingler le commentaire à sa création.",
		Example: "  kimai project comment add 42 --message \"Recette validée\" --pinned", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			message = strings.TrimSpace(message)
			if message == "" {
				return fmt.Errorf("--message doit contenir du texte")
			}
			id, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			comment, err := a.api.AddProjectComment(a.ctx, id, message, pinned)
			if err != nil {
				return err
			}
			return a.emit(comment, commentText(comment))
		}),
	}
	add.Flags().StringVar(&message, "message", "", "texte du commentaire")
	_ = add.MarkFlagRequired("message")
	add.Flags().BoolVar(&pinned, "pinned", false, "épingler le commentaire dès sa création")
	group.AddCommand(list, add, a.projectCommentPinCommand(true), a.projectCommentPinCommand(false), a.projectCommentDeleteCommand())
	return group
}

func (a *app) projectCommentPinCommand(pin bool) *cobra.Command {
	action, summary := "pin", "Épingler un commentaire du projet"
	if !pin {
		action, summary = "unpin", "Désépingler un commentaire du projet"
	}
	var commentID int
	cmd := &cobra.Command{
		Use: action + " [projet]", Short: summary,
		Long:    "La CLI lit l’état actuel du commentaire et change son épingle uniquement si nécessaire.",
		Example: "  kimai project comment " + action + " 42 --comment 15", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if commentID <= 0 {
				return fmt.Errorf("--comment attend un identifiant positif")
			}
			id, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			comment, err := a.api.SetProjectCommentPinned(a.ctx, id, commentID, pin)
			if err != nil {
				return err
			}
			return a.emit(comment, commentText(comment))
		}),
	}
	cmd.Flags().IntVar(&commentID, "comment", 0, "identifiant du commentaire")
	_ = cmd.MarkFlagRequired("comment")
	return cmd
}

func (a *app) projectCommentDeleteCommand() *cobra.Command {
	var commentID int
	cmd := &cobra.Command{
		Use: "delete [projet]", Short: "Supprimer un commentaire du projet",
		Long:    "La suppression du commentaire exige une confirmation ou --yes.",
		Example: "  kimai project comment delete 42 --comment 15 --yes", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if commentID <= 0 {
				return fmt.Errorf("--comment attend un identifiant positif")
			}
			id, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			if err := a.confirm(fmt.Sprintf("Supprimer le commentaire #%d du projet #%d ?", commentID, id)); err != nil {
				return err
			}
			if err := a.api.DeleteProjectComment(a.ctx, id, commentID); err != nil {
				return err
			}
			return a.emit(map[string]int{"project_id": id, "comment_id": commentID}, fmt.Sprintf("Commentaire #%d supprimé du projet #%d.", commentID, id))
		}),
	}
	cmd.Flags().IntVar(&commentID, "comment", 0, "identifiant du commentaire à supprimer")
	_ = cmd.MarkFlagRequired("comment")
	a.yesFlag(cmd)
	return cmd
}
