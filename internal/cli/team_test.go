package cli

import (
	"encoding/csv"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/report"
)

type teamResponse struct {
	report.Report
	Scope, Warning string
	Active         []struct {
		ID            int
		User, Project kimai.Ref
		Begin         string
		Elapsed       int `json:"elapsed_seconds"`
	}
}

func TestTeamReportAcrossUsersProjectsAndPages(t *testing.T) {
	self := readEntry(1, "2026-12-06T23:00:00Z", "2026-12-07T00:00:00Z", 3600)
	self["user"] = map[string]any{"id": 7, "username": "alice"}
	other := readEntry(2, "2026-12-07T09:00:00Z", "2026-12-07T09:30:00Z", 1800)
	other["user"] = map[string]any{"id": 8, "alias": "Bob", "username": "private-login"}
	other["project"] = map[string]any{"id": 43, "name": "Apollo", "customer": 3}
	other["billable"], other["description"] = false, "private-notes"
	more := readEntry(3, "2026-12-07T10:00:00Z", "2026-12-07T10:10:00Z", 600)
	more["user"], more["project"] = other["user"], other["project"]
	active := readEntry(4, "2026-12-07T23:15:00Z", "", 0)
	active["user"], active["end"], active["duration"], active["description"] = other["user"], nil, nil, "private-timer"
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/timesheets" || q.Get("user") != "all" || q.Get("full") != "1" ||
			q.Has("project") || q.Has("active") || q.Has("billable") ||
			q.Get("begin") != "2026-12-07T00:00:00" || q.Get("end") != "2026-12-13T23:59:59" {
			t.Errorf("unexpected team query: %s", r.URL)
		}
		w.Header().Set("X-Total-Pages", "2")
		w.Header().Set("X-Total-Count", "4")
		w.Header().Set("X-Page", q.Get("page"))
		switch q.Get("page") {
		case "1":
			readReply(t, w, []any{self, other})
		case "2":
			readReply(t, w, []any{more, active})
		default:
			t.Errorf("unexpected page: %s", r.URL)
		}
	})
	result := runReadCLI(t, tr, false, "report", "--period", "week", "--all-users", "--group-by", "user,client,project", "--json")
	got := readData[teamResponse](t, result)
	if got.Scope != "all_visible_users" || got.Warning == "" || strings.Contains(result.stdout, "private-") ||
		!slices.Equal(got.Groups, []string{"user", "client", "project"}) || len(got.Rows) != 2 || len(got.Active) != 1 {
		t.Fatal(result.stdout)
	}
	total := got.Total
	if total.Count != 3 || total.DurationSeconds != 6000 || total.BillableSeconds == nil || *total.BillableSeconds != 4200 ||
		total.NonBillableSeconds == nil || *total.NonBillableSeconds != 1800 {
		t.Fatalf("incorrect completed totals: %s", result.stdout)
	}
	bob, alice := got.Rows[0], got.Rows[1]
	if alice.Dimensions["user"] != "alice" || alice.Dimensions["client"] != "Acme" || alice.IDs["project"] != 42 ||
		bob.IDs["user"] != 8 || bob.Dimensions["user"] != "Bob" || bob.IDs["project"] != 43 || bob.DurationSeconds != 2400 ||
		bob.BillableSeconds == nil || *bob.BillableSeconds != 600 || bob.NonBillableSeconds == nil || *bob.NonBillableSeconds != 1800 {
		t.Fatalf("incorrect breakdown: %+v", got.Rows)
	}
	timer := got.Active[0]
	if timer.ID != 4 || timer.User.ID != 8 || timer.Project.ID != 42 || timer.Begin != "2026-12-08T00:15:00+01:00" || timer.Elapsed != 900 {
		t.Fatalf("incorrect active timer: %+v", timer)
	}
}

func TestTeamReportForbiddenNeverFallsBack(t *testing.T) {
	for _, denied := range []string{"1", "2"} {
		t.Run("page"+denied, func(t *testing.T) {
			tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != "/timesheets" || q.Get("user") != "all" {
					t.Errorf("unexpected fallback: %s", r.URL)
				}
				if q.Get("page") == denied {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.Header().Set("X-Total-Pages", "2")
				readReply(t, w, []any{readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)})
			})
			result := runReadCLI(t, tr, false, "report", "--all-users")
			if err := result.envelope(t, "forbidden"); result.exit != 4 || len(err.Data) != 0 {
				t.Fatalf("expected refusal without partial data: %+v", result)
			}
		})
	}
}

func TestTeamReportUnconfirmedVisibility(t *testing.T) {
	for _, entries := range [][]any{{}, {readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)}} {
		tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.URL.Path != "/timesheets" || q.Get("user") != "all" || q.Get("begin") != "2026-12-01T00:00:00" || q.Get("end") != "2026-12-31T23:59:59" {
				t.Errorf("unexpected team defaults: %s", r.URL)
			}
			readReply(t, w, entries)
		})
		got := readData[teamResponse](t, runReadCLI(t, tr, false, "report", "--all-users"))
		if !strings.Contains(got.Warning, "view_other_timesheet") || got.Total.Count != len(entries) ||
			!slices.Equal(got.Groups, []string{"user", "client", "project"}) || got.Active == nil {
			t.Fatalf("team scope not clear: %+v", got)
		}
		file := runReadCLI(t, tr, false, "report", "--all-users", "--csv")
		if file.exit != 0 || !strings.Contains(file.stdout, "\ntotal,") || !strings.Contains(file.stdout, "view_other_timesheet") {
			t.Fatalf("CSV missing total or visibility warning: %+v", file)
		}
	}
}

func TestReportTeamScopeIsExplicit(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/timesheets" || q.Has("user") || q.Get("active") != "0" {
			t.Errorf("unexpected personal query: %s", r.URL)
		}
		self := readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
		other := readEntry(2, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
		other["user"] = 8
		readReply(t, w, []any{self, other})
	})
	result := runReadCLI(t, tr, false, "report")
	got := readData[report.Report](t, result)
	data := readData[map[string]any](t, result)
	if !slices.Equal(got.Groups, []string{"project"}) || got.Total.Count != 1 || got.Total.DurationSeconds != 3600 ||
		data["scope"] != nil || data["warning"] != nil || data["active"] != nil {
		t.Fatalf("personal report changed: %s", result.stdout)
	}
	runReadCLI(t, tr, false, "report", "--group-by", "user").envelope(t, "usage")
	for _, command := range []string{"list", "today", "week", "month", "status"} {
		runReadCLI(t, tr, false, command, "--all-users").envelope(t, "usage")
	}
}

func TestTeamReportFiltersAndExports(t *testing.T) {
	done := readEntry(1, "2026-12-07T23:00:00Z", "2026-12-07T23:10:00Z", 540)
	done["user"] = map[string]any{"id": 8, "alias": "@Alex"}
	done["billable"] = false
	active := readEntry(2, "2026-12-07T23:10:00Z", "", 7200)
	active["user"], active["description"] = done["user"], "private-notes"
	outside := readEntry(3, "2026-12-07T22:59:59Z", "", 0)
	wrongProject := readEntry(4, "2026-12-08T05:00:00Z", "2026-12-08T06:00:00Z", 3600)
	wrongProject["project"] = 44
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/timesheets" || q.Get("user") != "all" || q.Get("begin") != "2026-12-08T00:00:00" ||
			q.Get("end") != "2026-12-08T23:59:59" || q.Get("project") != "42" || q.Get("tags[]") != "bugfix" {
			t.Errorf("incorrect filters: %s", r.URL)
		}
		readReply(t, w, []any{done, active, outside, wrongProject})
	})
	args := []string{"report", "--all-users", "--from", "2026-12-08", "--to", "2026-12-08", "--project", "42", "--tag", "bugfix", "--group-by", "day,user,project"}
	plain := runReadCLI(t, tr, false, append(args, "--plain")...)
	for _, want := range []string{"partielle", "2026-12-08", "@Alex (#8)", "Atlas (#42)", "0h09", "En cours · hors total", "#2", "0h20"} {
		if plain.exit != 0 || !strings.Contains(plain.stdout, want) || strings.Contains(plain.stdout, "private-") {
			t.Fatalf("want %q in team text: %+v", want, plain)
		}
	}
	file := runReadCLI(t, tr, false, append(args, "--csv")...)
	rows, err := csv.NewReader(strings.NewReader(file.stdout)).ReadAll()
	if err != nil || len(rows) != 4 || file.exit != 0 || file.stderr != "" || strings.Contains(file.stdout, "private-") {
		t.Fatalf("team CSV: %+v %v", file, err)
	}
	for i, want := range []map[string]string{
		{"row_type": "group", "day": "2026-12-08", "user_id": "8", "user": "'@Alex", "project_id": "42", "duration_seconds": "540"},
		{"row_type": "total", "count": "1", "duration_seconds": "540", "billable_seconds": "0", "non_billable_seconds": "540", "scope": "all_visible_users"},
		{"row_type": "active", "user": "'@Alex", "entry_id": "2", "begin": "2026-12-08T00:10:00+01:00", "elapsed_seconds": "1200", "duration_seconds": ""},
	} {
		for key, value := range want {
			if col := slices.Index(rows[0], key); col < 0 || rows[i+1][col] != value {
				t.Errorf("row %d: want %s=%q in %v", i+1, key, value, rows)
			}
		}
	}
	if col := slices.Index(rows[0], "warning"); col < 0 || !strings.Contains(rows[2][col], "partielle") {
		t.Fatalf("missing visibility warning: %v", rows)
	}
}

func TestTeamReportRejectsIncompleteData(t *testing.T) {
	for _, tc := range []struct{ field, code string }{
		{"user", "invalid_response"}, {"project", "invalid_response"}, {"duration", "invalid_response"}, {"duplicate", "pagination"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			e := readEntry(1, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
			delete(e, tc.field)
			tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.field == "duplicate" {
					w.Header().Set("X-Total-Pages", "2")
				}
				readReply(t, w, []any{e})
			})
			runReadCLI(t, tr, false, "report", "--all-users").envelope(t, tc.code)
			if file := runReadCLI(t, tr, false, "report", "--all-users", "--csv"); file.exit == 0 || file.stdout != "" {
				t.Fatalf("partial CSV: %+v", file)
			}
		})
	}
}
