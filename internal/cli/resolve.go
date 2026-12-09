package cli

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/playmoweb/kimai-cli/internal/config"
	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/tracking"
	"github.com/playmoweb/kimai-cli/internal/ui"
	"github.com/spf13/cobra"
)

const projectKind = "un projet"

func idArg(s string) (int, error) {
	id, err := strconv.Atoi(strings.TrimPrefix(s, "#"))
	if err != nil || id < 1 {
		return 0, fmt.Errorf("identifiant invalide %q", s)
	}
	return id, nil
}

func (a *app) choose(kind, value string, options []kimai.Option, inherited bool) (kimai.Option, error) {
	matches := make([]kimai.Option, 0)
	id, _ := idArg(value)
	for _, o := range options {
		if o.ID <= 0 {
			continue
		}
		if value == "" || id == o.ID || id == 0 && strings.EqualFold(o.Name, value) {
			matches = append(matches, o)
		}
	}
	if len(matches) == 1 && value != "" {
		return matches[0], nil
	}
	msg := "Choisissez " + kind
	code := "ambiguous"
	if len(matches) == 0 {
		msg = fmt.Sprintf("Aucun résultat pour %s %q.", kind, value)
		code = "not_found"
		if inherited {
			matches = options
			msg = "L’activité héritée est incompatible. Choisissez une activité."
		}
	} else if value != "" {
		msg = fmt.Sprintf("Plusieurs résultats pour %s %q.", kind, value)
	}
	if len(matches) == 0 || !a.interactive() {
		e := output.Fail(code, msg, "Indiquez un identifiant valide pour "+kind+".")
		e.Data = matches
		return kimai.Option{}, e
	}
	labels := make([]string, len(matches))
	details := make([]string, len(matches))
	for i, o := range matches {
		labels[i], details[i] = a.optionLabel(kind, o)
	}
	idx, err := ui.Select(a.in, a.diagnostics, msg, labels, details...)
	if err != nil {
		return kimai.Option{}, err
	}
	return matches[idx], nil
}

func (a *app) optionLabel(kind string, o kimai.Option) (label, detail string) {
	parent := o.ParentTitle
	if parent == "" && o.Customer.ID > 0 {
		parent = o.Customer.String()
	}
	if parent != "" {
		parent += " · "
	}
	if kind == projectKind {
		detail = tracking.NewProjectDates(o.Start, o.End, a.now).Label()
	}
	return fmt.Sprintf("#%d  %s%s", o.ID, parent, o.Name), detail
}

func (a *app) project(value string, day time.Time) (kimai.Option, error) {
	items, err := a.listProjects(false)
	if err != nil {
		return kimai.Option{}, err
	}
	// Kimai normally filters by today. Use the entry's own day for selection
	// and keep repository configuration independent of the current date.
	valid := items[:0]
	for _, p := range items {
		if !day.IsZero() && !tracking.NewProjectDates(p.Start, p.End, a.now).Contains(day) {
			continue
		}
		valid = append(valid, p)
	}
	return a.choose(projectKind, value, valid, false)
}

func (a *app) activity(p kimai.Option, value string, inherited bool) (kimai.Option, error) {
	q := url.Values{"project": {strconv.Itoa(p.ID)}}
	options, err := a.api.Options(a.ctx, "activities", q)
	if err != nil {
		return kimai.Option{}, err
	}
	valid := options[:0]
	for _, o := range options {
		if o.Project.ID == p.ID || o.Project.ID == 0 && (p.GlobalActivities == nil || *p.GlobalActivities) {
			valid = append(valid, o)
		}
	}
	return a.choose("une activité", value, valid, inherited)
}

func defaults() (config.Project, string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return config.Project{}, "", err
	}
	p, path, err := config.Load(dir)
	if err != nil {
		return p, path, output.Fail("configuration", err.Error(), "Vérifiez .kimai/config.json.")
	}
	return p, path, nil
}

func (a *app) resolve(project, activity string, day time.Time) (kimai.Option, kimai.Option, error) {
	d, _, err := defaults()
	if err != nil {
		return kimai.Option{}, kimai.Option{}, err
	}
	if project == "" && d.Project != 0 {
		project = strconv.Itoa(d.Project)
	}
	inherited := activity == "" && d.Activity != 0
	if inherited {
		activity = strconv.Itoa(d.Activity)
	}
	p, err := a.project(project, day)
	if err != nil {
		return p, kimai.Option{}, err
	}
	act, err := a.activity(p, activity, inherited)
	return p, act, err
}

func (a *app) registerConfig(root *cobra.Command) {
	rootConfig := &cobra.Command{Use: "config", Short: "Gérer les valeurs partagées du dépôt"}
	show := func(p config.Project, path string) error {
		if path == "" {
			return a.emit(map[string]any{"source": nil, "defaults": nil}, "Aucune configuration de dépôt.")
		}
		return a.emit(map[string]any{"source": path, "defaults": p}, fmt.Sprintf("%s\nProjet #%d · Activité %s", output.Clean(path), p.Project, activityLabel(p.Activity)))
	}
	var activity string
	save := &cobra.Command{Use: "project [projet]", Short: "Enregistrer les valeurs du dépôt Git", Args: cobra.MaximumNArgs(1), Example: "  kimai config project Atlas --activity Dev", RunE: a.online(func(cmd *cobra.Command, args []string) error {
		value := ""
		if len(args) > 0 {
			value = args[0]
		}
		p, err := a.project(value, time.Time{})
		if err != nil {
			return err
		}
		d := config.Project{Project: p.ID}
		if activity != "" {
			act, err := a.activity(p, activity, false)
			if err != nil {
				return err
			}
			d.Activity = act.ID
		}
		dir, err := os.Getwd()
		if err != nil {
			return err
		}
		path, err := config.Save(dir, d)
		if err != nil {
			return output.Fail("configuration", err.Error(), "Exécutez la commande dans un dépôt Git accessible.")
		}
		return show(d, path)
	})}
	save.Flags().StringVar(&activity, "activity", "", "activité par défaut (nom ou ID)")
	rootConfig.AddCommand(save, &cobra.Command{Use: "show", Short: "Afficher les valeurs du dépôt et leur origine", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		p, path, err := defaults()
		if err != nil {
			return err
		}
		return show(p, path)
	}})
	root.AddCommand(rootConfig)
}

func activityLabel(id int) string {
	if id == 0 {
		return "à préciser"
	}
	return fmt.Sprintf("#%d", id)
}
