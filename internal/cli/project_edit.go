package cli

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/tracking"
	"github.com/spf13/cobra"
)

type projectFlag struct {
	flag, field, help string
}

var projectTextFlags = []projectFlag{
	{"number", "number", "numéro du projet"},
	{"description", "comment", "description du projet"},
	{"invoice-text", "invoiceText", "libellé sur les factures"},
	{"order-number", "orderNumber", "référence de commande"},
	{"color", "color", "couleur de la palette configurée dans Kimai"},
}

var projectDateFlags = []projectFlag{
	{"start", "start", "date de début"},
	{"end", "end", "date de fin"},
	{"order-date", "orderDate", "date de commande"},
	{"locked-until", "lockedUntil", "verrouiller les saisies jusqu’à cette date incluse (Kimai 2.66+)"},
}

var projectBoolFlags = []projectFlag{
	{"billable", "billable", "rendre le projet facturable"},
	{"visible", "visible", "rendre le projet visible"},
	{"global-activities", "globalActivities", "autoriser les activités globales"},
}

func (a *app) projectCreateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "create <nom>", Short: "Créer un projet pour un client",
		Long:    "Le nom et le client sont obligatoires. Kimai applique ses valeurs par défaut aux champs omis. Les dates de début et de fin sont inclusives.",
		Example: "  kimai project create Atlas --client 3 --start 2027-01-01 --time-budget 40h --json",
		Args:    cobra.ExactArgs(1),
	}
	configureProjectFlags(cmd, true)
	_ = cmd.MarkFlagRequired("client")
	cmd.Flags().IntSlice("team", nil, "identifiant d’équipe à associer à la création (répétable)")
	cmd.RunE = a.online(func(cmd *cobra.Command, args []string) error {
		fields, err := a.projectFields(cmd, true)
		if err != nil {
			return err
		}
		fields["name"] = strings.TrimSpace(args[0])
		teams, _ := cmd.Flags().GetIntSlice("team")
		if cmd.Flags().Changed("team") {
			if len(teams) == 0 || slices.ContainsFunc(teams, func(id int) bool { return id <= 0 }) {
				return fmt.Errorf("--team attend des identifiants positifs")
			}
			slices.Sort(teams)
			fields["teams"] = slices.Compact(teams)
		}
		return a.saveProject(0, fields)
	})
	return cmd
}

func (a *app) projectEditCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "edit [projet]", Short: "Modifier les champs d’un projet",
		Long:    "Indiquez le projet par son ID, son nom exact, ou avec --current pour le projet du dépôt. Seuls les champs fournis sont modifiés. Retirez une date avec son option --clear, par exemple --clear-end.",
		Example: "  kimai project edit 42 --end 2027-06-30\n  kimai project edit --current --clear-end\n  kimai project edit Atlas --visible=false",
		Args:    cobra.MaximumNArgs(1),
	}
	configureProjectFlags(cmd, false)
	cmd.Flags().String("name", "", "nouveau nom du projet")
	cmd.RunE = a.online(func(cmd *cobra.Command, args []string) error {
		fields, err := a.projectFields(cmd, false)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("name") {
			name := strings.TrimSpace(cmd.Flags().Lookup("name").Value.String())
			if name == "" {
				return fmt.Errorf("--name attend un nom non vide")
			}
			fields["name"] = name
		}
		if len(fields) == 0 {
			return fmt.Errorf("indiquez au moins un champ à modifier")
		}
		id, err := a.projectTarget(cmd, args)
		if err != nil {
			return err
		}
		return a.saveProject(id, fields)
	})
	return cmd
}

func configureProjectFlags(cmd *cobra.Command, create bool) {
	f := cmd.Flags()
	f.String("client", "", "nom exact ou identifiant du client")
	for _, opt := range projectTextFlags {
		f.String(opt.flag, "", opt.help)
	}
	for _, opt := range projectDateFlags {
		f.String(opt.flag, "", opt.help+" (AAAA-MM-JJ)")
		if !create {
			f.Bool("clear-"+opt.flag, false, "retirer la valeur de --"+opt.flag)
			cmd.MarkFlagsMutuallyExclusive(opt.flag, "clear-"+opt.flag)
		}
	}
	for _, opt := range projectBoolFlags {
		f.Bool(opt.flag, false, opt.help+" (--"+opt.flag+"=false pour désactiver)")
	}
	f.String("budget", "", "budget monétaire dans la devise du client, par exemple 1250.50")
	f.String("time-budget", "", "budget temps, par exemple 40h, 12h30 ou 0")
	f.String("budget-type", "", "périodicité du budget (month ou all)")
}

var projectAmount = regexp.MustCompile(`^[0-9]+([.][0-9]{1,2})?$`)

func (a *app) projectFields(cmd *cobra.Command, create bool) (map[string]any, error) {
	f := cmd.Flags()
	fields := make(map[string]any)
	for _, opt := range projectTextFlags {
		if f.Changed(opt.flag) {
			value, _ := f.GetString(opt.flag)
			fields[opt.field] = strings.TrimSpace(value)
		}
	}
	for _, opt := range projectDateFlags {
		if f.Changed(opt.flag) {
			value, _ := f.GetString(opt.flag)
			day, err := time.Parse(time.DateOnly, value)
			if err != nil || day.Year() == 0 || value != day.Format(time.DateOnly) {
				return nil, fmt.Errorf("--%s attend une date valide au format AAAA-MM-JJ", opt.flag)
			}
			fields[opt.field] = value
		} else if !create {
			if clear, _ := f.GetBool("clear-" + opt.flag); clear {
				fields[opt.field] = nil
			}
		}
	}
	for _, opt := range projectBoolFlags {
		if f.Changed(opt.flag) {
			fields[opt.field], _ = f.GetBool(opt.flag)
		}
	}
	if f.Changed("budget") {
		amount, _ := f.GetString("budget")
		if !projectAmount.MatchString(amount) {
			return nil, fmt.Errorf("--budget attend un montant positif ou nul avec au plus deux décimales")
		}
		amount = strings.TrimLeft(amount, "0")
		if amount == "" || amount[0] == '.' {
			amount = "0" + amount
		}
		fields["budget"] = amount
	}
	if f.Changed("time-budget") {
		value, _ := f.GetString("time-budget")
		seconds := int64(0)
		if value != "0" {
			d, err := tracking.ParseDuration(value)
			if err != nil {
				return nil, fmt.Errorf("--time-budget : %w", err)
			}
			seconds = int64(d / time.Second)
		}
		fields["timeBudget"] = seconds
	}
	if f.Changed("budget-type") {
		value, _ := f.GetString("budget-type")
		switch value {
		case "month":
			fields["budgetType"] = value
		case "all":
			fields["budgetType"] = nil
		default:
			return nil, fmt.Errorf("--budget-type attend month ou all")
		}
	}
	if f.Changed("client") {
		value, _ := f.GetString("client")
		query, err := a.query(filters{client: value}, time.Time{}, time.Time{})
		if err != nil {
			return nil, err
		}
		id, err := idArg(query.Get("customer"))
		if err != nil {
			return nil, err
		}
		fields["customer"] = id
	}
	return fields, nil
}

func (a *app) saveProject(id int, fields map[string]any) error {
	start, _ := fields["start"].(string)
	end, _ := fields["end"].(string)
	if start != "" && end != "" && start > end {
		return fmt.Errorf("la date de fin %s précède le début %s", end, start)
	}
	record, err := a.api.SaveProject(a.ctx, id, fields)
	if err != nil {
		return err
	}
	if _, changed := fields["invoiceText"]; changed && record["invoiceText"] == nil {
		record["warning"], _ = json.Marshal("Kimai a accepté la requête mais sa réponse ne permet pas de vérifier le libellé de facture.")
	}
	return a.emit(record, formatProjectRecord(record, fields))
}

func formatProjectRecord(record kimai.ProjectRecord, fields map[string]any) string {
	var name string
	_ = json.Unmarshal(record["name"], &name)
	var b strings.Builder
	fmt.Fprintf(&b, "Projet #%d  %s", record.ID(), output.Clean(name))
	for _, item := range []struct{ field, label string }{
		{"customer", "Client"}, {"number", "Numéro"}, {"comment", "Description"},
		{"start", "Début"}, {"end", "Fin"}, {"lockedUntil", "Saisies verrouillées jusqu’au"},
		{"visible", "Visible"}, {"billable", "Facturable"}, {"globalActivities", "Activités globales"},
		{"budget", "Budget monétaire (devise du client)"}, {"timeBudget", "Budget temps"}, {"budgetType", "Périodicité"},
		{"orderNumber", "Référence de commande"}, {"orderDate", "Date de commande"}, {"invoiceText", "Libellé de facture"},
		{"color", "Couleur"}, {"teams", "Équipes"},
	} {
		raw := record[item.field]
		if _, requested := fields[item.field]; !requested || raw == nil {
			continue
		}
		value := string(raw)
		switch item.field {
		case "customer":
			var customer kimai.Ref
			_ = json.Unmarshal(raw, &customer)
			value = fmt.Sprintf("#%d", customer.ID)
			if customer.Name == "" {
				_ = json.Unmarshal(record["parentTitle"], &customer.Name)
			}
			if customer.Name != "" {
				value += "  " + customer.Name
			}
		case "teams":
			var teams []kimai.Ref
			_ = json.Unmarshal(raw, &teams)
			labels := make([]string, len(teams))
			for i, team := range teams {
				labels[i] = fmt.Sprintf("#%d", team.ID)
			}
			value = strings.Join(labels, ", ")
		case "timeBudget":
			seconds := fields[item.field].(int64)
			value = output.Duration(int(seconds))
			if seconds%60 != 0 {
				value = (time.Duration(seconds) * time.Second).String()
			}
		case "start", "end", "orderDate", "lockedUntil":
			value = "—"
			if date, ok := fields[item.field].(string); ok {
				t, _ := time.Parse(time.DateOnly, date)
				value = t.Format("02/01/2006")
			}
		case "budgetType":
			value = "sur toute la durée du projet"
			if fields[item.field] == "month" {
				value = "mensuelle"
			}
		default:
			switch string(raw) {
			case "null":
				value = "—"
			case "true":
				value = "oui"
			case "false":
				value = "non"
			default:
				var s string
				if json.Unmarshal(raw, &s) == nil {
					value = s
				}
			}
		}
		fmt.Fprintf(&b, "\n%s  %s", item.label, output.Clean(value))
	}
	var warning string
	if json.Unmarshal(record["warning"], &warning) == nil && warning != "" {
		fmt.Fprintf(&b, "\nAttention — %s", output.Clean(warning))
	}
	return b.String()
}
