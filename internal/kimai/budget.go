package kimai

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"time"

	"github.com/playmoweb/kimai-cli/internal/output"
)

// ProjectBudget distinguishes a hidden time budget from an explicit zero.
type ProjectBudget struct {
	Option
	TimeBudget *int64 `json:"timeBudget"`
	BudgetType string `json:"budgetType"`
}

func (c *Client) ProjectBudget(ctx context.Context, id int) (ProjectBudget, error) {
	var project ProjectBudget
	_, err := c.request(ctx, "GET", fmt.Sprintf("/projects/%d", id), nil, nil, &project)
	if err != nil {
		return project, err
	}
	switch {
	case project.ID != id:
		return project, output.Fail("invalid_response", "Kimai a renvoyé un autre projet.", "Vérifiez l’identifiant du projet.")
	case project.TimeBudget == nil:
		return project, output.Fail("forbidden", "Le budget temps du projet est inaccessible.", "Vérifiez les droits de consultation du budget dans Kimai.")
	case *project.TimeBudget < 0 || (project.BudgetType != "" && project.BudgetType != "month"):
		return project, output.Fail("invalid_response", "Le budget ou sa périodicité est inconnu.", "Vérifiez le budget du projet dans Kimai.")
	}
	if project.Customer.Name == "" {
		project.Customer.Name = project.ParentTitle
	}
	return project, nil
}

// Keep team data confined to this read. Never retain descriptions, rates or
// individual timesheets in the result used by the CLI.
type budgetEntry struct {
	ID       int     `json:"id"`
	Project  Ref     `json:"project"`
	User     Ref     `json:"user"`
	Begin    string  `json:"begin"`
	End      *string `json:"end"`
	Duration *int64  `json:"duration"`
	Billable *bool   `json:"billable"`
}

type ProjectUsage struct {
	Total, Billable int64
	IncludesOthers  bool
}

func (c *Client) ProjectUsage(ctx context.Context, id, account int, begin, end time.Time) (ProjectUsage, error) {
	q := url.Values{"project": {strconv.Itoa(id)}, "user": {"all"}, "active": {"0"}}
	if !begin.IsZero() {
		q.Set("begin", begin.Format(LocalTime))
		q.Set("end", end.Format(LocalTime))
	}
	entries, err := pages[budgetEntry](ctx, c, "/timesheets", q)
	if err != nil {
		return ProjectUsage{}, err
	}
	var usage ProjectUsage
	seen := make(map[int]bool, len(entries))
	for _, e := range entries {
		if e.Project.ID <= 0 {
			return ProjectUsage{}, output.Fail("invalid_response", "Projet manquant sur une saisie.", "Vérifiez les droits de lecture des saisies.")
		}
		if e.Project.ID != id || e.End == nil || *e.End == "" {
			continue
		}
		start, startErr := parseTime(e.Begin)
		stop, endErr := parseTime(*e.End)
		if startErr != nil || endErr != nil || stop.Before(start) || e.ID <= 0 || e.User.ID <= 0 ||
			e.Billable == nil || e.Duration == nil || *e.Duration < 0 || *e.Duration > math.MaxInt64-usage.Total {
			return ProjectUsage{}, output.Fail("invalid_response", "Impossible de calculer le budget avec des saisies incomplètes ou invalides.", "Vérifiez les durées, la facturabilité et les droits de lecture.")
		}
		if !begin.IsZero() && (start.Before(begin) || start.After(end)) {
			continue
		}
		if seen[e.ID] {
			return ProjectUsage{}, output.Fail("pagination", "Une saisie apparaît plusieurs fois dans les résultats.", "Relancez la consultation du budget.")
		}
		seen[e.ID] = true
		usage.IncludesOthers = usage.IncludesOthers || e.User.ID != account
		usage.Total += *e.Duration
		if *e.Billable {
			usage.Billable += *e.Duration
		}
	}
	return usage, nil
}
