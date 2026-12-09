package report

import (
	"encoding/csv"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

func TestProjectDatesInPersonalReport(t *testing.T) {
	first := entry(1, 42, "Atlas", 1, true)
	first.Tags = []string{"dev", "test"}
	second := entry(2, 43, "Atlas", 2, false)
	r, err := Build([]kimai.Entry{first, second}, []string{"project", "tag"}, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	dates := &tracking.ProjectDates{Start: new("2026-03-01"), End: new("2026-11-30"), DaysRemaining: new(-9)}
	for i := range r.Rows {
		if r.Rows[i].IDs["project"] == 42 {
			r.Rows[i].ProjectDates = dates
		} else {
			r.Rows[i].ProjectDates = &tracking.ProjectDates{Unavailable: true}
		}
	}
	r.ProjectDatesWarning = "Dates indisponibles pour le projet #43."
	text := r.Text()
	if strings.Count(text, "Dépassée de 9 j") != 2 || !strings.Contains(text, "01/03/2026") || !strings.Contains(text, "30/11/2026") ||
		!strings.Contains(text, "Indisponible") || strings.Count(text, r.ProjectDatesWarning) != 1 {
		t.Fatal(text)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Rows    []map[string]any
		Total   map[string]any
		Warning string `json:"project_dates_warning"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.Warning != r.ProjectDatesWarning || len(result.Rows) != 3 || result.Rows[0]["project_start"] != "2026-03-01" ||
		result.Rows[0]["project_end"] != "2026-11-30" || result.Rows[0]["project_days_remaining"] != -9.0 ||
		result.Total["duration_seconds"] != 10800.0 {
		t.Fatal(string(raw))
	}
	for _, field := range []string{"project_start", "project_end", "project_days_remaining"} {
		if value, ok := result.Rows[2][field]; !ok || value != nil {
			t.Errorf("expected null %s: %s", field, raw)
		}
		if _, ok := result.Total[field]; ok {
			t.Errorf("unexpected %s in total: %s", field, raw)
		}
	}
	rows := csvRecords(t, r)
	if len(rows) != 3 || rows[0]["report_duration_seconds"] != "10800" || rows[0]["project_start"] != "2026-03-01" ||
		rows[0]["project_end"] != "2026-11-30" || rows[1]["project_days_remaining"] != "-9" || rows[1]["project_dates_warning"] != "" ||
		rows[2]["project_end"] != "" || rows[2]["project_days_remaining"] != "" || !strings.Contains(rows[2]["project_dates_warning"], "#43") {
		t.Fatal(rows)
	}
}

func TestTeamProjectDateColumns(t *testing.T) {
	done, active := entry(1, 42, "Atlas", 2, true), entry(2, 42, "Atlas", 1, true)
	active.End = time.Time{}
	for _, group := range []string{"project", "user"} {
		r, err := BuildTeam([]kimai.Entry{done, active}, []string{group}, 1, done.End)
		if err != nil {
			t.Fatal(err)
		}
		if group == "project" {
			r.Rows[0].ProjectDates = &tracking.ProjectDates{End: new("2026-12-09"), DaysRemaining: new(0)}
		}
		var out strings.Builder
		if err := r.CSV(&out); err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
		if err != nil || len(rows) != 4 {
			t.Fatalf("CSV: %v, %v", rows, err)
		}
		if group == "user" {
			if strings.Contains(out.String(), "project_start") || strings.Contains(r.Text(), "Échéance") {
				t.Fatal(out.String())
			}
			continue
		}
		i := slices.Index(rows[0], "warning")
		if i < 0 || !slices.Equal(rows[0][i+1:], []string{"project_start", "project_end", "project_days_remaining"}) ||
			!slices.Equal(rows[1][i+1:], []string{"", "2026-12-09", "0"}) || rows[2][i] != r.Warning ||
			!slices.Equal(rows[2][i+1:], []string{"", "", ""}) || !slices.Equal(rows[3][i+1:], []string{"", "", ""}) {
			t.Fatal(out.String())
		}
		if text := r.Text(); strings.Count(text, "Aujourd’hui") != 1 || !strings.Contains(text, "09/12/2026") {
			t.Fatal(text)
		}
	}
}

func TestProjectDatesRetainKnownBoundInCSV(t *testing.T) {
	r := Report{Groups: []string{"project"}, Rows: []Row{{
		IDs:          map[string]int{"project": 42},
		ProjectDates: &tracking.ProjectDates{End: new("2026-12-24"), DaysRemaining: new(15), Unavailable: true},
	}}}
	row := csvRecords(t, r)[0]
	if row["project_start"] != "" || row["project_end"] != "2026-12-24" || row["project_days_remaining"] != "15" ||
		!strings.Contains(row["project_dates_warning"], "#42") {
		t.Fatal(row)
	}
}

func TestWeekAndBudgetProjectDates(t *testing.T) {
	a, b := entry(1, 42, "Atlas", 1, true), entry(2, 43, "Atlas", 2, false)
	dates := map[int]*tracking.ProjectDates{
		42: {End: new("2026-12-24"), DaysRemaining: new(15)},
		43: {Start: new("2026-03-01")},
	}
	week := Week([]kimai.Entry{a, b}, a.Begin.AddDate(0, 0, -1), dates)
	lines := strings.Split(week, "\n")
	if len(lines) != 4 || !strings.Contains(lines[1], "Dans 15 j") || !strings.Contains(lines[2], "01/03/2026") ||
		!strings.HasSuffix(lines[3], "3h00") {
		t.Fatal(week)
	}
	budget := Budget{Project: a.Project, Period: "2026-12", ProjectDates: dates[42]}
	if text := budget.Text(); !strings.Contains(text, "24/12/2026") || !strings.Contains(text, "Dans 15 j") || !strings.Contains(text, "2026-12") {
		t.Fatal(text)
	}
	raw, err := json.Marshal(budget)
	if err != nil || !strings.Contains(string(raw), `"project_start":null`) || !strings.Contains(string(raw), `"project_days_remaining":15`) {
		t.Fatalf("budget: %s, %v", raw, err)
	}
}
