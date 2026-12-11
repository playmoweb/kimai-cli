package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/spf13/cobra"
)

func (a *app) projectMetaCommand() *cobra.Command {
	group := projectGroup("meta", "Gérer les champs personnalisés d’un projet")
	list := &cobra.Command{
		Use: "list [projet]", Short: "Lire les champs personnalisés visibles",
		Long:    "Kimai renvoie les noms et valeurs des champs personnalisés visibles du projet.",
		Example: "  kimai project meta list --current", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			project, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			fields, err := a.api.ProjectMetaFields(a.ctx, project)
			if err != nil {
				return err
			}
			lines := []string{fmt.Sprintf("Champs personnalisés du projet #%d", project)}
			for _, field := range fields {
				lines = append(lines, projectMetaText(field))
			}
			if len(fields) == 0 {
				lines = append(lines, "Aucun champ visible.")
			}
			return a.emit(fields, strings.Join(lines, "\n"))
		}),
	}

	var name, value string
	set := &cobra.Command{
		Use: "set [projet]", Short: "Modifier la valeur d’un champ personnalisé",
		Long:    "Le champ doit déjà être configuré dans Kimai. Indiquez sa valeur avec --value. Un champ masqué peut être enregistré sans que Kimai renvoie sa valeur.",
		Example: "  kimai project meta set Atlas --name reference --value A-24", Args: cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(name) == "" || !cmd.Flags().Changed("value") {
				return fmt.Errorf("indiquez le nom du champ avec --name et sa valeur avec --value")
			}
			project, err := a.projectTarget(cmd, args)
			if err != nil {
				return err
			}
			fields, err := a.api.SetProjectMetaField(a.ctx, project, name, value)
			if err != nil {
				return err
			}
			for _, field := range fields {
				if strings.EqualFold(field.Name, name) && field.Value != nil {
					data := map[string]any{"project": project, "name": field.Name, "value": field.Value, "value_returned": true}
					if !field.Matches(value) {
						err := output.Fail("write_mismatch", "La valeur du champ renvoyée par Kimai diffère de la valeur demandée.", fmt.Sprintf("Relisez les champs avec kimai project meta list %d.", project))
						err.Data = data
						return err
					}
					return a.emit(data, fmt.Sprintf("Projet #%d  %s", project, projectMetaText(field)))
				}
			}
			return a.emit(map[string]any{"project": project, "name": name, "value_returned": false},
				fmt.Sprintf("Projet #%d  %s  Modification acceptée. La valeur est absente de la réponse.", project, output.Clean(name)))
		}),
	}
	set.Flags().StringVar(&name, "name", "", "nom du champ configuré dans Kimai")
	set.Flags().StringVar(&value, "value", "", "valeur du champ, y compris une chaîne vide explicite")
	group.AddCommand(list, set)
	return group
}

func projectMetaText(field kimai.ProjectMetaField) string {
	value := string(field.Value)
	if len(field.Value) > 0 && field.Value[0] == '"' {
		_ = json.Unmarshal(field.Value, &value)
	}
	return output.Clean(field.Name) + "  " + output.Clean(value)
}
