package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/ui"
	"github.com/spf13/cobra"
)

type stopResult struct {
	ID       int    `json:"id"`
	OK       bool   `json:"ok"`
	Code     string `json:"code,omitempty"`
	Error    string `json:"error,omitempty"`
	Duration int    `json:"duration,omitempty"`
}

func (a *app) stopOne(id int) (kimai.Entry, error) {
	e, err := a.api.Stop(a.ctx, id)
	if err != nil && output.AsError(err).Code == "write_unconfirmed" {
		// Only re-read the original target. Retrying "stop" could select another timer.
		if saved, check := a.api.Entry(a.ctx, id); check == nil && saved.User.ID == a.user.ID && !saved.End.IsZero() {
			e, err = saved, nil
		}
	}
	if err != nil {
		return e, err
	}
	if e.User.ID != a.user.ID {
		return e, output.Fail("write_unconfirmed", "Propriétaire non confirmé après arrêt.", "Vérifiez la saisie dans Kimai.")
	}
	e.Localize(a.now)
	return e, nil
}

func (a *app) stopCommand() *cobra.Command {
	var all bool
	cmd := &cobra.Command{Use: "stop [id]", Short: "Arrêter un ou plusieurs chronomètres", Long: "Avec plusieurs chronomètres, précisez un identifiant ou choisissez au terminal. --all exige une confirmation ou --yes.", Example: "  kimai stop 142\n  kimai stop --all --yes", Args: cobra.MaximumNArgs(1)}
	cmd.Flags().BoolVar(&all, "all", false, "arrêter tous les chronomètres du compte")
	a.yesFlag(cmd)
	cmd.RunE = a.online(func(cmd *cobra.Command, args []string) error {
		if all && len(args) > 0 {
			return fmt.Errorf("--all est incompatible avec un identifiant")
		}
		items, err := a.active()
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return output.Fail("not_found", "Aucun chronomètre actif.", "Utilisez kimai status.")
		}
		if all {
			return a.stopAll(items)
		}
		index := 0
		if len(args) > 0 {
			id, err := idArg(args[0])
			if err != nil {
				return err
			}
			index = slices.IndexFunc(items, func(e kimai.Entry) bool { return e.ID == id })
			if index < 0 {
				return output.Fail("not_found", "Ce chronomètre n’est pas actif sur votre compte.", "Utilisez kimai status.")
			}
		} else if len(items) > 1 {
			if !a.interactive() {
				e := output.Fail("ambiguous", "Plusieurs chronomètres sont actifs.", "Indiquez un ID avec kimai stop <id>.")
				e.Data = items
				return e
			}
			labels := make([]string, len(items))
			for i, e := range items {
				labels[i] = label(e) + " · " + output.Duration(*e.Elapsed)
			}
			index, err = ui.Select(a.in, a.diagnostics, "Quel chronomètre arrêter ?", labels)
			if err != nil {
				return err
			}
		}
		e, err := a.stopOne(items[index].ID)
		if err != nil {
			return err
		}
		e.Project = items[index].Project
		e.Activity = items[index].Activity
		return a.emit(e, fmt.Sprintf("Chronomètre arrêté · %s · %s", label(e), output.Duration(e.Duration)))
	})
	return cmd
}

func (a *app) stopAll(items []kimai.Entry) error {
	if a.interactive() {
		fmt.Fprintln(a.diagnostics, activeText(items))
	}
	if err := a.confirm(fmt.Sprintf("Arrêter les %d chronomètres du compte ?", len(items))); err != nil {
		return err
	}
	results := make([]stopResult, 0, len(items))
	var text strings.Builder
	count := 0
	for _, item := range items {
		e, err := a.stopOne(item.ID)
		r := stopResult{ID: item.ID, OK: err == nil}
		if err != nil {
			failure := output.AsError(err)
			r.Error = failure.Message
			r.Code = failure.Code
		} else {
			r.Duration = e.Duration
			count++
			fmt.Fprintf(&text, "#%d arrêté · %s\n", item.ID, output.Duration(e.Duration))
		}
		results = append(results, r)
	}
	if count != len(items) {
		code := "partial_failure"
		if count == 0 {
			code = "stop_failed"
		}
		e := output.Fail(code, fmt.Sprintf("%d arrêt(s) confirmé(s) sur %d.", count, len(items)), "Vérifiez les identifiants en échec avant de réessayer.")
		e.Data = results
		return e
	}
	return a.emit(results, text.String())
}
