package cli

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHistoricalReportProjectLookup(t *testing.T) {
	var calls atomic.Int32
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/timesheets":
			if r.URL.Query().Has("user") {
				t.Error("personal report requested team hours")
			}
			entry := readEntry(1, "2026-11-25T08:00:00Z", "2026-11-25T09:00:00Z", 3600)
			entry["project"] = 42
			readReply(t, w, []any{entry})
		case "/projects/42":
			calls.Add(1)
			fmt.Fprint(w, `{"id":42,"start":null,"end":"2026-12-05"}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	result := runReadCLI(t, tr, false, "report", "--period", "last-month", "--group-by", "project,tag")
	got := readData[struct{ Rows []map[string]any }](t, result)
	if len(got.Rows) != 2 || calls.Load() != 1 {
		t.Fatal(result.stdout, calls.Load())
	}
	for _, row := range got.Rows {
		if row["project_end"] != "2026-12-05" || row["project_days_remaining"] != -3.0 {
			t.Fatal(result.stdout)
		}
	}
}

func TestProjectDatesWeekAndMonth(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/timesheets":
			entry := readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
			entry["project"] = map[string]any{"id": 42, "name": "Atlas", "start": nil, "end": "2026-12-08"}
			readReply(t, w, []any{entry})
		case "/timesheets/active":
			fmt.Fprint(w, "[]")
		default:
			t.Errorf("unexpected request with expanded project: %s", r.URL)
		}
	})
	for _, cmd := range []string{"week", "month"} {
		result := runReadCLI(t, tr, false, cmd)
		got := readData[struct {
			Report struct{ Rows []map[string]any }
			Daily  []map[string]any
		}](t, result)
		if len(got.Report.Rows) != 1 || got.Report.Rows[0]["project_days_remaining"] != 0.0 ||
			cmd == "week" && (len(got.Daily) != 1 || got.Daily[0]["project_end"] != "2026-12-08") {
			t.Fatal(result.stdout)
		}
		if plain := runReadCLI(t, tr, true, cmd); !strings.Contains(plain.stdout, "Aujourd’hui") {
			t.Fatal(plain)
		}
	}
}

func TestMissingProjectDatesKeepReport(t *testing.T) {
	for _, team := range []bool{false, true} {
		t.Run(fmt.Sprintf("team=%t", team), func(t *testing.T) {
			var calls atomic.Int32
			tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/projects/42":
					calls.Add(1)
					w.WriteHeader(http.StatusForbidden)
				case "/timesheets":
					entry := readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
					entry["project"] = map[string]any{"id": 42, "name": "Atlas"}
					readReply(t, w, []any{entry})
				default:
					t.Errorf("unexpected request: %s", r.URL)
				}
			})
			args := []string{"report", "--group-by", "project,tag"}
			warning := "project_dates_warning"
			if team {
				args = append(args, "--all-users")
				warning = "warning"
			}
			result := runReadCLI(t, tr, false, args...)
			got := readData[map[string]any](t, result)
			if calls.Load() != 1 || got["total"].(map[string]any)["duration_seconds"] != 3600.0 || !strings.Contains(fmt.Sprint(got[warning]), "Dates de projet indisponibles pour #42.") {
				t.Fatal(result.stdout)
			}
			for _, raw := range got["rows"].([]any) {
				row := raw.(map[string]any)
				for _, k := range []string{"project_start", "project_end", "project_days_remaining"} {
					if v, ok := row[k]; !ok || v != nil {
						t.Fatal(row)
					}
				}
			}
			plain := runReadCLI(t, tr, true, args...)
			if strings.Count(plain.stdout, "Dates de projet indisponibles pour #42.") != 1 || !strings.Contains(plain.stdout, "Indisponible") {
				t.Fatal(plain)
			}
			export := runReadCLI(t, tr, false, append(args, "--csv")...)
			rows, err := csv.NewReader(strings.NewReader(export.stdout)).ReadAll()
			if err != nil || len(rows) < 3 {
				t.Fatal(err, export)
			}
			idx := slices.Index(rows[0], warning)
			if idx < 0 || !strings.Contains(rows[len(rows)-1][idx], "#42") || calls.Load() != 3 {
				t.Fatal(rows, calls.Load())
			}
		})
	}
}

func TestTeamProjectDatesWithoutBudgetAccess(t *testing.T) {
	for _, denied := range []bool{false, true} {
		tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/timesheets":
				if r.URL.Query().Has("active") {
					t.Error("unexpected usage lookup")
				}
				e := readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
				e["project"] = map[string]any{"id": 42, "name": "Atlas", "start": nil, "end": "2026-12-10"}
				readReply(t, w, []any{e})
			case "/projects/42":
				if denied {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				fmt.Fprint(w, `{"id":42,"name":"Atlas","start":null,"end":"2026-12-10"}`)
			default:
				t.Errorf("unexpected request %s", r.URL)
			}
		})
		result := runReadCLI(t, tr, false, "report", "--all-users")
		got := readData[struct {
			Rows    []map[string]any
			Warning string
		}](t, result)
		if len(got.Rows) != 1 || got.Rows[0]["project_days_remaining"] != 2.0 || !strings.Contains(got.Warning, "Budget temps inaccessible") || strings.Contains(got.Warning, "Dates de projet indisponibles") {
			t.Fatal(result.stdout)
		}
	}
}

func TestPartialProjectDateSurvivesUnavailableDetail(t *testing.T) {
	for _, team := range []bool{false, true} {
		tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/timesheets":
				e := readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
				e["project"] = map[string]any{"id": 42, "name": "Atlas", "end": "2026-12-10"}
				readReply(t, w, []any{e})
			case "/projects/42":
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				t.Errorf("unexpected request %s", r.URL)
			}
		})
		args := []string{"report"}
		if team {
			args = append(args, "--all-users")
		}
		result := runReadCLI(t, tr, false, args...)
		got := readData[struct{ Rows []map[string]any }](t, result)
		if len(got.Rows) != 1 || got.Rows[0]["project_days_remaining"] != 2.0 || got.Rows[0]["project_end"] != "2026-12-10" || !strings.Contains(result.stdout, "Dates de projet indisponibles pour #42.") {
			t.Fatal(result.stdout)
		}
	}
}

func TestComplementaryProjectDates(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/timesheets" {
				t.Errorf("both bounds already available: %s", r.URL)
				w.WriteHeader(http.StatusForbidden)
				return
			}
			first := readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
			second := readEntry(2, "2026-12-07T09:00:00Z", "2026-12-07T10:00:00Z", 3600)
			first["project"] = map[string]any{"id": 42, "start": "2026-10-01"}
			second["project"] = map[string]any{"id": 42, "end": "2026-12-10"}
			if reverse {
				first, second = second, first
			}
			readReply(t, w, []any{first, second})
		})
		result := runReadCLI(t, tr, false, "report")
		got := readData[struct{ Rows []map[string]any }](t, result)
		if len(got.Rows) != 1 || got.Rows[0]["project_start"] != "2026-10-01" || got.Rows[0]["project_days_remaining"] != 2.0 || strings.Contains(result.stdout, "project_dates_warning") {
			t.Fatal(result.stdout)
		}
	}
}
