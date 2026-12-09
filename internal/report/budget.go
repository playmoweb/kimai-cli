package report

import (
	"fmt"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

// Budget reports hours, not the monetary budget or individual contributors.
type Budget struct {
	Project            kimai.Ref `json:"project"`
	Customer           kimai.Ref `json:"customer,omitzero"`
	Scope              string    `json:"scope"`
	Period             string    `json:"period"`
	BudgetSeconds      *int64    `json:"budget_seconds"`
	ConsumedSeconds    int64     `json:"consumed_seconds"`
	RemainingSeconds   *int64    `json:"remaining_seconds"`
	OverrunSeconds     *int64    `json:"overrun_seconds"`
	ConsumedPercent    *float64  `json:"consumed_percent"`
	TotalSeconds       int64     `json:"total_seconds"`
	NonBillableSeconds int64     `json:"non_billable_seconds"`
	Warning            string    `json:"warning,omitempty"`
	*tracking.ProjectDates
}

func ProjectBudget(p kimai.ProjectBudget, usage kimai.ProjectUsage, period string) Budget {
	b := Budget{
		Project: kimai.Ref{ID: p.ID, Name: p.Name}, Customer: p.Customer,
		Scope: "all_visible_users", Period: period, TotalSeconds: usage.Total,
		ConsumedSeconds: usage.Billable, NonBillableSeconds: usage.Total - usage.Billable,
	}
	if p.TimeBudget != nil && *p.TimeBudget > 0 {
		b.BudgetSeconds = p.TimeBudget
		b.RemainingSeconds = new(max(*p.TimeBudget-usage.Billable, 0))
		b.OverrunSeconds = new(max(usage.Billable-*p.TimeBudget, 0))
		b.ConsumedPercent = new(100 * float64(usage.Billable) / float64(*p.TimeBudget))
	}
	// Kimai silently falls back to the current user without view_other_timesheet.
	if !usage.IncludesOthers {
		b.Warning = "Aucune saisie d’un autre compte n’est visible. Le solde peut être incomplet. Vérifiez le droit view_other_timesheet dans Kimai."
	}
	return b
}

func (b Budget) Text() string {
	var out strings.Builder
	if b.Customer.Name != "" {
		fmt.Fprintf(&out, "%s · ", output.Clean(b.Customer.Name))
	}
	fmt.Fprintln(&out, name(b.Project.Name, b.Project.ID))
	if b.ProjectDates != nil {
		start, end, countdown := b.ProjectDates.TextFields()
		fmt.Fprintf(&out, "Début du projet  %s\nFin du projet    %s\nÉchéance         %s\n", start, end, countdown)
	}
	period := b.Period
	if period == "all" {
		period = "historique complet"
	}
	fmt.Fprintf(&out, "Toutes les personnes visibles · %s\n\n", period)
	if b.BudgetSeconds == nil {
		fmt.Fprintln(&out, "Budget temps     Non défini")
	} else {
		fmt.Fprintln(&out, "Budget temps    ", seconds(b.BudgetSeconds))
	}
	fmt.Fprintf(&out, "Consommé         %s", duration(b.ConsumedSeconds))
	if b.ConsumedPercent != nil {
		fmt.Fprintf(&out, " (%s)", percent(b.ConsumedPercent))
	}
	fmt.Fprintf(&out, "\nRestant          %s\n", seconds(b.RemainingSeconds))
	if b.OverrunSeconds != nil && *b.OverrunSeconds > 0 {
		fmt.Fprintln(&out, "Dépassement     ", seconds(b.OverrunSeconds))
	}
	if b.NonBillableSeconds != 0 {
		fmt.Fprintf(&out, "Temps total      %s dont %s non facturables\n", duration(b.TotalSeconds), duration(b.NonBillableSeconds))
	}
	if b.Warning != "" {
		fmt.Fprintf(&out, "\nAttention — %s\n", b.Warning)
	}
	return out.String()
}
