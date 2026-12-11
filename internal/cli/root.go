// Package cli wires Cobra commands to a single personal Kimai session.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/playmoweb/kimai-cli/internal/auth"
	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/ui"
)

type app struct {
	ctx                          context.Context
	in                           io.Reader
	out, diagnostics             io.Writer
	ttyIn, ttyOut                bool
	json, plain, agent, yes, csv bool
	transport                    http.RoundTripper
	clock                        func() time.Time
	api                          *kimai.Client
	user                         kimai.User
	creds                        auth.Credentials
	now                          time.Time
}

func terminal(v any) bool { f, ok := v.(*os.File); return ok && term.IsTerminal(int(f.Fd())) }
func Run(ctx context.Context, version string, args []string, in io.Reader, out, diagnostics io.Writer) int {
	a := &app{ctx: ctx, in: in, out: out, diagnostics: diagnostics, ttyIn: terminal(in), ttyOut: terminal(out), clock: time.Now}
	return a.run(version, args)
}
func (a *app) machine() bool     { return a.agent || a.json || (!a.ttyOut && !a.plain && !a.csv) }
func (a *app) interactive() bool { return a.ttyIn && a.ttyOut && !a.machine() && !a.csv }
func (a *app) emit(data any, text string) error {
	if a.machine() {
		return json.NewEncoder(a.out).Encode(output.Result{OK: true, Data: data})
	}
	_, err := fmt.Fprintln(a.out, strings.TrimRight(text, "\n"))
	return err
}
func (a *app) confirm(question string) error {
	if a.yes {
		return nil
	}
	if !a.interactive() {
		return output.Fail("confirmation_required", question, "Confirmez explicitement avec --yes.")
	}
	ok, err := ui.Confirm(a.in, a.diagnostics, question)
	if err != nil {
		return err
	}
	if !ok {
		return output.Fail("cancelled", "Opération annulée.", "")
	}
	return nil
}
func (a *app) connect() error {
	cr, err := auth.Load()
	if err != nil {
		return output.Fail("authentication", err.Error(), "Utilisez kimai auth login ou fournissez KIMAI_URL et KIMAI_TOKEN.")
	}
	a.creds = cr
	a.api = kimai.New(cr.URL, cr.Token, a.transport)
	a.user, err = a.api.Me(a.ctx)
	if err != nil {
		return err
	}
	if a.user.Timezone == "" {
		return output.Fail("configuration", "Fuseau du compte absent.", "Vérifiez votre profil Kimai.")
	}
	loc, err := time.LoadLocation(a.user.Timezone)
	if err != nil {
		return output.Fail("configuration", "Fuseau du compte inconnu.", "Vérifiez votre profil Kimai.")
	}
	a.now = a.clock().In(loc)
	return nil
}

func (a *app) run(version string, args []string) int {
	root := &cobra.Command{Use: "kimai", Short: "Suivez vos heures et analysez vos temps dans Kimai.", Version: version, SilenceErrors: true, SilenceUsage: true}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetIn(a.in)
	root.SetOut(a.out)
	root.SetErr(a.diagnostics)
	root.SetArgs(args)
	root.SetVersionTemplate("kimai {{.Version}}\n")
	f := root.PersistentFlags()
	f.BoolVar(&a.json, "json", false, "produire une réponse JSON sans interaction")
	f.BoolVar(&a.plain, "plain", false, "forcer la sortie texte")
	f.BoolVar(&a.agent, "agent", false, "décrire la commande en JSON avec --help")
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if a.json && a.plain || a.csv && (a.json || a.plain || a.agent) {
			return fmt.Errorf("choisissez un seul format parmi --json, --plain et --csv")
		}
		if a.agent {
			return fmt.Errorf("utilisez --agent avec --help")
		}
		// An explicitly empty shell variable must never select repository
		// defaults, change the date or broaden the scope of a query.
		for _, name := range []string{"project", "activity", "client", "from", "to", "duration", "date", "period"} {
			if f := cmd.Flags().Lookup(name); f != nil && f.Changed && strings.TrimSpace(f.Value.String()) == "" {
				return fmt.Errorf("--%s ne peut pas être vide", name)
			}
		}
		for _, arg := range args {
			if strings.TrimSpace(arg) == "" {
				return fmt.Errorf("argument vide, indiquez un nom ou un identifiant")
			}
		}
		return nil
	}
	standardHelp := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if a.agent || a.json {
			a.json = true
			_ = a.emit(describe(cmd), "")
			return
		}
		standardHelp(cmd, args)
	})
	a.registerAuth(root)
	a.registerConfig(root)
	a.registerRead(root)
	root.AddCommand(a.projectsCommand(), a.projectCommand(), a.budgetCommand())
	a.registerWrite(root)
	root.AddCommand(&cobra.Command{Use: "commands", Short: "Découvrir les commandes sans connexion", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		list := []specification{}
		var text strings.Builder
		var visit func(*cobra.Command)
		visit = func(c *cobra.Command) {
			for _, sub := range c.Commands() {
				if !sub.IsAvailableCommand() || sub.Name() == "help" {
					continue
				}
				if sub.Runnable() {
					list = append(list, describe(sub))
					fmt.Fprintf(&text, "%-34s %s\n", sub.UseLine(), sub.Short)
				}
				visit(sub)
			}
		}
		visit(root)
		return a.emit(list, text.String())
	}})
	if err := root.ExecuteContext(a.ctx); err != nil {
		e := output.AsError(err)
		if a.machine() {
			_ = json.NewEncoder(a.out).Encode(e)
		} else {
			fmt.Fprintln(a.diagnostics, "Erreur —", output.Clean(e.Message))
			if e.Hint != "" {
				fmt.Fprintln(a.diagnostics, output.Clean(e.Hint))
			}
			if e.Data != nil {
				b, _ := json.MarshalIndent(e.Data, "", "  ")
				fmt.Fprintln(a.diagnostics, string(b))
			}
		}
		return e.Exit
	}
	return 0
}

type flagInfo struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Usage   string `json:"usage"`
	Default string `json:"default,omitempty"`
}
type specification struct {
	Command     string            `json:"command"`
	Usage       string            `json:"usage"`
	Summary     string            `json:"summary"`
	Flags       []flagInfo        `json:"flags"`
	Examples    string            `json:"examples,omitempty"`
	Constraints string            `json:"constraints,omitempty"`
	Children    []string          `json:"subcommands,omitempty"`
	Recovery    map[string]string `json:"recovery,omitempty"`
}

func describe(cmd *cobra.Command) specification {
	s := specification{Command: cmd.CommandPath(), Usage: cmd.UseLine(), Summary: cmd.Short, Examples: cmd.Example, Constraints: cmd.Long, Flags: []flagInfo{}}
	switch s.Command {
	case "kimai start", "kimai add", "kimai edit", "kimai stop", "kimai delete":
		s.Recovery = map[string]string{
			"write_mismatch": "Relire la saisie retournée avant toute correction.",
			"validation":     "Vérifier le détail des champs et les règles de l’instance.",
		}
		if cmd.Name() == "start" || cmd.Name() == "add" {
			s.Recovery["creation_unconfirmed"] = "Vérifier list et status sans rejouer la création."
		} else {
			s.Recovery["write_unconfirmed"] = "Relire la cible avant toute nouvelle écriture."
		}
		if cmd.Name() == "stop" {
			s.Recovery["partial_failure"] = "Vérifier les seuls ID en échec dans data."
		}
		if cmd.Name() == "start" {
			s.Recovery["refresh_failed"] = "Consulter status sans répéter start."
		}
	}
	if !cmd.HasSubCommands() && strings.HasPrefix(s.Command, "kimai project ") && cmd.Name() != "list" {
		s.Recovery = map[string]string{
			"validation":     "Vérifier les champs signalés, les droits et le contrat de l’instance dans /api/doc.",
			"forbidden":      "Vérifier les permissions du compte pour cette opération.",
			"write_mismatch": "Relire les valeurs enregistrées sur le projet ou l’élément concerné.",
		}
		code := "write_unconfirmed"
		if s.Command == "kimai project create" || s.Command == "kimai project rate add" || s.Command == "kimai project comment add" {
			code = "creation_unconfirmed"
		}
		s.Recovery[code] = "Relire le projet ou l’élément concerné dans Kimai avant toute nouvelle écriture."
	}
	if s.Recovery != nil && cmd.Flags().Lookup("yes") != nil {
		s.Recovery["confirmation_required"] = "Obtenir une confirmation explicite avant --yes."
	}
	cmd.InitDefaultHelpFlag()
	for _, flags := range []*pflag.FlagSet{cmd.LocalFlags(), cmd.InheritedFlags()} {
		flags.VisitAll(func(f *pflag.Flag) {
			if !f.Hidden {
				s.Flags = append(s.Flags, flagInfo{f.Name, f.Value.Type(), f.Usage, f.DefValue})
			}
		})
	}
	for _, sub := range cmd.Commands() {
		if sub.IsAvailableCommand() {
			s.Children = append(s.Children, sub.Name())
		}
	}
	return s
}

func (a *app) online(action func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if err := a.connect(); err != nil {
			return err
		}
		return action(cmd, args)
	}
}
