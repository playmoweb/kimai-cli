package cli

import (
	"fmt"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/report"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

// Expanded timesheets usually include both project dates, even when null.
// Keep this cache local to the command and never reuse it across accounts.
func (a *app) expandedDates(entries []kimai.Entry) map[int]*tracking.ProjectDates {
	dates := make(map[int]*tracking.ProjectDates)
	for _, entry := range entries {
		p, id := entry.ProjectDetails, entry.Project.ID
		if p == nil || id <= 0 || dates[id] != nil && !dates[id].Unavailable {
			continue
		}
		d := tracking.NewProjectDates(p.Start, p.End, a.now)
		d.Unavailable = d.Unavailable || !p.Complete
		// Different expanded entries may supply complementary bounds.
		if other := dates[id]; d.Unavailable && other != nil {
			if d.Start == nil {
				d.Start = other.Start
			}
			if d.End == nil {
				d.End, d.DaysRemaining = other.End, other.DaysRemaining
			}
			d.Unavailable = d.Start == nil || d.End == nil
		}
		dates[id] = d
	}
	return dates
}

// Personal reports only need project metadata. Never fetch team usage here.
func (a *app) personalProjectDates(r *report.Report, entries []kimai.Entry) map[int]*tracking.ProjectDates {
	expanded := a.expandedDates(entries)
	dates := make(map[int]*tracking.ProjectDates)
	for _, row := range r.Rows {
		id := row.IDs["project"]
		if dates[id] != nil {
			continue
		}
		d := expanded[id]
		if id > 0 && (d == nil || d.Unavailable) {
			if p, err := a.api.Project(a.ctx, id); err == nil {
				d = tracking.NewProjectDates(p.Start, p.End, a.now)
			}
		}
		if d == nil {
			d = &tracking.ProjectDates{Unavailable: true}
		}
		dates[id] = d
	}
	r.ProjectDatesWarning = attachProjectDates(r.Rows, dates)
	return dates
}

func attachProjectDates(rows []report.Row, dates map[int]*tracking.ProjectDates) string {
	var unavailable []string
	seen := make(map[int]bool)
	for i := range rows {
		id := rows[i].IDs["project"]
		rows[i].ProjectDates = dates[id]
		if dates[id] != nil && dates[id].Unavailable && !seen[id] {
			seen[id] = true
			label := fmt.Sprintf("#%d", id)
			if id == 0 {
				label = "un projet sans identifiant"
			}
			unavailable = append(unavailable, label)
		}
	}
	if len(unavailable) == 0 {
		return ""
	}
	return "Dates de projet indisponibles pour " + strings.Join(unavailable, ", ") + "."
}
