package cli

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/tracking"
	"github.com/spf13/cobra"
)

type changes struct {
	project, activity, description, tags string
	billable                             bool
	tracking.Input
}

func (a *app) registerWrite(root *cobra.Command) {
	for _, spec := range []struct{ name, use, short, rules, example string }{
		{"add", "add [projet]", "Enregistrer un créneau terminé", "Début et fin, début et durée, ou durée avec heure par défaut de Kimai. Indiquez le projet et l’activité ou configurez le dépôt.", "kimai add Atlas --activity Dev --date yesterday --from 09:00 --duration 1h30"},
		{"start", "start [projet]", "Lancer un chronomètre", "Avec un chronomètre actif, confirmez au terminal ou avec --yes. Le serveur fixe le nombre de chronomètres simultanés.", "kimai start Atlas --activity Dev"},
		{"edit", "edit <id>", "Corriger sa propre saisie", "Seuls les champs passés à la commande sont modifiés. --tags remplace la liste des tags.", "kimai edit 142 --description \"Correction login\""},
	} {
		var ch changes
		cmd := &cobra.Command{Use: spec.use, Short: spec.short, Long: spec.rules, Example: "  " + spec.example, Args: cobra.MaximumNArgs(1)}
		f := cmd.Flags()
		f.StringVar(&ch.project, "project", "", "nom ou identifiant du projet")
		f.StringVar(&ch.activity, "activity", "", "nom ou identifiant de l’activité")
		f.StringVar(&ch.description, "description", "", "texte de la saisie")
		f.StringVar(&ch.tags, "tags", "", "liste complète des tags existants, séparés par des virgules")
		f.BoolVar(&ch.billable, "billable", false, "forcer le statut facturable (--billable=false pour non facturable)")
		if spec.name != "start" {
			f.StringVar(&ch.Date, "date", "", "AAAA-MM-JJ, today ou yesterday")
			f.StringVar(&ch.From, "from", "", "heure de début (HH:MM)")
			f.StringVar(&ch.To, "to", "", "heure de fin (HH:MM)")
			f.StringVar(&ch.Duration, "duration", "", "durée, par exemple 1h30 ou 90m")
		} else {
			a.yesFlag(cmd)
		}
		if spec.name == "edit" {
			cmd.Args = cobra.ExactArgs(1)
			cmd.RunE = a.online(func(c *cobra.Command, args []string) error { return a.edit(c, args[0], ch) })
		} else {
			cmd.RunE = a.online(func(c *cobra.Command, args []string) error {
				if len(args) > 0 {
					if c.Flags().Changed("project") {
						return fmt.Errorf("indiquez le projet une seule fois")
					}
					ch.project = args[0]
				}
				return a.create(c, ch, spec.name == "start")
			})
		}
		root.AddCommand(cmd)
	}
	del := &cobra.Command{Use: "delete <id>", Short: "Supprimer une saisie personnelle après confirmation", Long: "Vérifiez l’entrée. Sans terminal, --yes est obligatoire.", Example: "  kimai delete 143", Args: cobra.ExactArgs(1), RunE: a.online(func(c *cobra.Command, args []string) error {
		e, err := a.owned(args[0])
		if err != nil {
			return err
		}
		if !a.yes && a.interactive() {
			// Single-entry responses often contain only numeric relations.
			a.api.ResolveLabels(a.ctx, &e)
		}
		duration := output.Duration(e.Duration)
		if e.Elapsed != nil {
			duration = "en cours depuis " + output.Duration(*e.Elapsed)
		}
		desc := fmt.Sprintf("Supprimer %s · %s · %s · %s ?", label(e), e.Begin.Format("2006-01-02 15:04"), duration, output.Clean(e.Description))
		if err := a.confirm(desc); err != nil {
			return err
		}
		if err := a.api.Delete(a.ctx, e.ID); err != nil {
			return err
		}
		return a.emit(map[string]any{"id": e.ID, "deleted": true}, fmt.Sprintf("Saisie #%d supprimée.", e.ID))
	})}
	a.yesFlag(del)
	root.AddCommand(del, a.stopCommand())
}
func (a *app) yesFlag(c *cobra.Command) {
	c.Flags().BoolVar(&a.yes, "yes", false, "confirmer explicitement cette action")
}

func (a *app) owned(raw string) (kimai.Entry, error) {
	id, err := idArg(raw)
	if err != nil {
		return kimai.Entry{}, err
	}
	e, err := a.api.Entry(a.ctx, id)
	if err != nil {
		return e, err
	}
	if e.User.ID != a.user.ID {
		return e, output.Fail("forbidden", "Cette saisie n’appartient pas au compte connecté.", "Vérifiez son identifiant avec kimai list.")
	}
	e.Localize(a.now)
	return e, nil
}

func (a *app) fields(cmd *cobra.Command, ch changes) (map[string]any, error) {
	fields := map[string]any{}
	if cmd.Flags().Changed("description") {
		fields["description"] = ch.description
	}
	if cmd.Flags().Changed("billable") {
		fields["billable"] = ch.billable
	}
	if cmd.Flags().Changed("tags") {
		tags := []string{}
		for _, raw := range strings.Split(ch.tags, ",") {
			name := strings.TrimSpace(raw)
			if name == "" || slices.Contains(tags, name) {
				continue
			}
			// Some versions silently drop unknown tags. Resolve before submitting any write.
			options, err := a.api.Options(a.ctx, "tags/find", url.Values{"name": {name}})
			if err != nil {
				return nil, err
			}
			found := slices.ContainsFunc(options, func(o kimai.Option) bool { return o.Name == name })
			if !found {
				return nil, output.Fail("not_found", "Tag inconnu ou indisponible : "+name, "Utilisez un tag visible existant dans Kimai.")
			}
			tags = append(tags, name)
		}
		fields["tags"] = strings.Join(tags, ",")
	}
	return fields, nil
}

func verifyFields(fields map[string]any, e kimai.Entry) error {
	var missing []string
	if text, ok := fields["description"].(string); ok && text != e.Description {
		missing = append(missing, "description")
	}
	if _, closing := fields["end"]; closing && e.End.IsZero() {
		missing = append(missing, "end")
	}
	if raw, ok := fields["tags"].(string); ok {
		tags := strings.Split(raw, ",")
		if raw == "" {
			tags = nil
		}
		if len(tags) != len(e.Tags) || slices.ContainsFunc(tags, func(tag string) bool { return !slices.Contains(e.Tags, tag) }) {
			missing = append(missing, "tags")
		}
	}
	if billable, ok := fields["billable"].(bool); ok && (e.Billable == nil || *e.Billable != billable) {
		missing = append(missing, "billable")
	}
	if id, ok := fields["activity"].(int); ok && id != e.Activity.ID {
		missing = append(missing, "activity")
	}
	if id, ok := fields["project"].(int); ok && id != e.Project.ID {
		missing = append(missing, "project")
	}
	if len(missing) == 0 {
		return nil
	}
	er := output.Fail("write_mismatch", "Saisie enregistrée avec des valeurs différentes : "+strings.Join(missing, ", "), fmt.Sprintf("Vérifiez la saisie #%d sans la recréer.", e.ID))
	er.Data = e
	return er
}

func (a *app) create(cmd *cobra.Command, ch changes, running bool) error {
	var begin, end time.Time
	var settings kimai.Settings
	var err error
	if running || ch.From == "" && ch.Duration != "" {
		settings, err = a.api.Settings(a.ctx)
		if err != nil {
			return err
		}
	}
	if running {
		begin = a.now
	} else {
		begin, end, err = ch.Interval(a.now, settings.DefaultBegin)
		if err != nil {
			return err
		}
	}
	p, act, err := a.resolve(ch.project, ch.activity, begin)
	if err != nil {
		return err
	}
	fields, err := a.fields(cmd, ch)
	if err != nil {
		return err
	}
	fields["project"], fields["activity"] = p.ID, act.ID
	if running {
		active, err := a.active()
		if err != nil {
			return err
		}
		if len(active) > 0 {
			consequence := "Kimai applique sa limite de chronomètres."
			if settings.Limit == 1 {
				consequence = "Kimai arrêtera le chronomètre précédent."
			}
			if settings.Limit > len(active) {
				consequence = "Plusieurs chronomètres peuvent rester actifs."
			}
			if a.interactive() {
				fmt.Fprintln(a.diagnostics, activeText(active))
			}
			if err := a.confirm(fmt.Sprintf("%d en cours. %s Démarrer %s · %s ?", len(active), consequence, p.Name, act.Name)); err != nil {
				return err
			}
		}
	} else {
		fields["begin"] = begin.Format(kimai.LocalTime)
		fields["end"] = end.Format(kimai.LocalTime)
	}
	created, err := a.api.Create(a.ctx, fields)
	if err != nil {
		e := output.AsError(err)
		if e.Code == "validation" && !running && ch.From == "" {
			e.Hint = "En cas de chevauchement, précisez une autre heure avec --from."
		}
		return e
	}
	created.Localize(a.now)
	if created.User.ID != a.user.ID || created.End.IsZero() != running {
		er := output.Fail("write_mismatch", "Kimai a renvoyé un état inattendu.", fmt.Sprintf("Vérifiez la saisie #%d sans la recréer.", created.ID))
		er.Data = map[string]int{"id": created.ID}
		return er
	}
	if err := verifyFields(fields, created); err != nil {
		return err
	}
	if !running {
		return a.emit(created, "Saisie enregistrée\n"+entryTable([]kimai.Entry{created}))
	}
	active, err := a.active()
	if err != nil {
		er := output.Fail("refresh_failed", "Chronomètre créé, état des chronomètres non vérifié.", "Utilisez kimai status sans répéter start.")
		er.Data = created
		return er
	}
	return a.emit(map[string]any{"entry": created, "active": active}, "Chronomètre démarré.\n"+activeText(active))
}

func (a *app) edit(cmd *cobra.Command, raw string, ch changes) error {
	e, err := a.owned(raw)
	if err != nil {
		return err
	}
	fields, err := a.fields(cmd, ch)
	if err != nil {
		return err
	}
	begin := e.Begin
	if ch.Input != (tracking.Input{}) {
		from, to, err := ch.Edit(e.Begin, e.End)
		if err != nil {
			return err
		}
		begin = from
		if !from.Equal(e.Begin) {
			fields["begin"] = from.Format(kimai.LocalTime)
		}
		if !to.Equal(e.End) {
			fields["end"] = to.Format(kimai.LocalTime)
		}
	}
	if ch.project != "" || ch.activity != "" {
		project := ch.project
		if project == "" {
			project = strconv.Itoa(e.Project.ID)
		}
		p, err := a.project(project, begin)
		if err != nil {
			return err
		}
		actValue := ch.activity
		if actValue == "" {
			actValue = strconv.Itoa(e.Activity.ID)
		}
		act, err := a.activity(p, actValue, ch.activity == "")
		if err != nil {
			return err
		}
		if p.ID != e.Project.ID {
			fields["project"] = p.ID
		}
		if act.ID != e.Activity.ID {
			fields["activity"] = act.ID
		}
	}
	if len(fields) == 0 {
		return fmt.Errorf("aucune modification à appliquer")
	}
	updated, err := a.api.Update(a.ctx, e.ID, fields)
	if err != nil {
		return err
	}
	updated.Localize(a.now)
	if updated.User.ID != a.user.ID {
		return output.Fail("write_unconfirmed", "Propriétaire non confirmé après modification.", "Vérifiez la saisie dans Kimai.")
	}
	if err := verifyFields(fields, updated); err != nil {
		return err
	}
	return a.emit(updated, "Saisie modifiée\n"+entryTable([]kimai.Entry{updated}))
}
