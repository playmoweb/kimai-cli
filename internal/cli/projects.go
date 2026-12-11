package cli

import (
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/charmbracelet/x/ansi"
	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/tracking"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func (a *app) projectsCommand() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:     "projects [projet]",
		Short:   "Lister les projets ou consulter leurs dates et leur échéance",
		Long:    "Sans argument, affichez tous les projets visibles, même futurs ou échus, avec ou sans saisies. Indiquez un nom exact ou un ID pour consulter une fiche. Le décompte est relatif à aujourd’hui dans le fuseau du compte. Une échéance dépassée ne signifie pas que le projet est clôturé.",
		Example: "  kimai projects\n  kimai projects --all --json\n  kimai projects Atlas\n  kimai projects 42",
		Args:    cobra.MaximumNArgs(1),
		RunE: a.online(func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return a.showProject(args[0], all)
			}
			items, err := a.listProjects(all)
			if err != nil {
				return err
			}
			rows := make([]projectView, len(items))
			for i, item := range items {
				rows[i] = a.projectView(item)
			}
			if a.machine() {
				return a.emit(rows, "")
			}
			width := 0
			if f, ok := a.out.(*os.File); ok && a.ttyOut {
				width, _, _ = term.GetSize(int(f.Fd()))
			}
			return a.emit(rows, projectTable(rows, width))
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "inclure aussi les projets masqués accessibles")
	return cmd
}

func (a *app) listProjects(all bool) ([]kimai.Option, error) {
	visible := "1"
	if all {
		visible = "3"
	}
	items, err := a.api.Options(a.ctx, "projects", url.Values{"ignoreDates": {"1"}, "visible": {visible}})
	if err != nil {
		return nil, err
	}
	if !all {
		items = slices.DeleteFunc(items, func(p kimai.Option) bool { return p.Visible != nil && !*p.Visible })
	}
	return items, nil
}

func (a *app) projectID(value string, all bool) (int, error) {
	if id, err := idArg(value); err == nil {
		return id, nil
	}
	items, err := a.listProjects(all)
	if err != nil {
		return 0, err
	}
	item, err := a.choose(projectKind, value, items, false)
	return item.ID, err
}

func (a *app) showProject(value string, all bool) error {
	id, err := a.projectID(value, all)
	if err != nil {
		return err
	}
	item, err := a.api.Project(a.ctx, id)
	if err != nil {
		return err
	}
	if !all && item.Visible != nil && !*item.Visible {
		return output.Fail("not_found", fmt.Sprintf("Le projet #%d est masqué.", id), "Utilisez --all pour inclure les projets masqués.")
	}
	row := a.projectView(item)
	return a.emit(row, row.text())
}

type projectView struct {
	ID       int       `json:"id"`
	Name     string    `json:"name"`
	Customer kimai.Ref `json:"customer"`
	Visible  *bool     `json:"visible"`
	*tracking.ProjectDates
	Warning string `json:"warning,omitempty"`
}

func (a *app) projectView(p kimai.Option) projectView {
	row := projectView{
		ID: p.ID, Name: p.Name, Customer: p.Customer, Visible: p.Visible,
		ProjectDates: tracking.NewProjectDates(p.Start, p.End, a.now),
	}
	if row.Customer.Name == "" {
		row.Customer.Name = p.ParentTitle
	}
	if row.Unavailable {
		row.Warning = fmt.Sprintf("Dates indisponibles pour le projet #%d.", p.ID)
	}
	return row
}

func (p projectView) customerLabel() string {
	if p.Customer.Name == "" && p.Customer.ID == 0 {
		return "—"
	}
	return output.Clean(p.Customer.String())
}

func (p projectView) visibility() string {
	if p.Visible == nil {
		return "—"
	}
	if *p.Visible {
		return "Visible"
	}
	return "Masqué"
}

func (p projectView) text() string {
	start, end, countdown := p.TextFields()
	text := fmt.Sprintf("#%d  %s · %s\nVisibilité  %s\nDébut       %s\nFin         %s\nÉchéance    %s",
		p.ID, p.customerLabel(), output.Clean(p.Name), p.visibility(), start, end, countdown)
	if p.Warning != "" {
		text += "\nAttention — " + p.Warning
	}
	return text
}

func projectTable(rows []projectView, width int) string {
	if len(rows) == 0 {
		return "Aucun projet."
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tClient\tProjet\tDébut\tFin\tÉchéance\tVisibilité")
	for _, row := range rows {
		start, end, countdown := row.TextFields()
		fmt.Fprintf(w, "#%d\t%s\t%s\t%s\t%s\t%s\t%s\n", row.ID, row.customerLabel(), output.Clean(row.Name), start, end, countdown, row.visibility())
	}
	_ = w.Flush()
	// A single long name can push every deadline beyond the terminal edge.
	// Keep full names and put each project's dates on a separate line.
	if width > 0 {
		for line := range strings.SplitSeq(b.String(), "\n") {
			if ansi.StringWidth(line) > width {
				b.Reset()
				for _, row := range rows {
					fmt.Fprintf(&b, "#%d  %s · %s · %s\n  %s\n", row.ID, row.customerLabel(), output.Clean(row.Name), row.visibility(), row.Label())
				}
				break
			}
		}
	}
	for _, row := range rows {
		if row.Warning != "" {
			fmt.Fprintln(&b, "Attention — "+row.Warning)
		}
	}
	return b.String()
}
