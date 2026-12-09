package cli

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
)

type budgetResponse struct {
	Project     struct{ ID int }
	Scope       string
	Budget      *int     `json:"budget_seconds"`
	Consumed    int      `json:"consumed_seconds"`
	Total       int      `json:"total_seconds"`
	NonBillable int      `json:"non_billable_seconds"`
	Remaining   *int     `json:"remaining_seconds"`
	Overrun     int      `json:"overrun_seconds"`
	Percent     *float64 `json:"consumed_percent"`
	Warning     string
}

func budgetServer(t *testing.T, project string, entries http.HandlerFunc) http.RoundTripper {
	t.Helper()
	return readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/projects/42":
			fmt.Fprint(w, project)
		case "/timesheets":
			q := r.URL.Query()
			if q.Get("user") != "all" || q.Get("project") != "42" || q.Get("active") != "0" || q.Has("activity") || q.Has("billable") {
				t.Errorf("incorrect budget scope: %v", q)
			}
			if entries == nil {
				t.Error("unexpected timesheet query")
				return
			}
			entries(w, r)
		default:
			t.Errorf("unexpected request: %s", r.URL)
		}
	})
}

func TestBudgetAcrossUsersAndPages(t *testing.T) {
	tr := budgetServer(t, `{"id":42,"name":"Atlas","parentTitle":"Acme","customer":3,"timeBudget":144000,"budgetType":null}`, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("begin") {
			t.Errorf("lifetime budget truncated: %v", q)
		}
		w.Header().Set("X-Total-Pages", "2")
		w.Header().Set("X-Total-Count", "5")
		w.Header().Set("X-Page", q.Get("page"))
		switch q.Get("page") {
		case "1":
			self := readEntry(1, "2026-12-03T09:00:00+0100", "2026-12-03T13:00:00+0100", 14400)
			wrong := readEntry(2, "2026-12-04T10:00:00+0100", "2026-12-04T11:00:00+0100", 3600)
			wrong["project"] = 43
			running := readEntry(3, "2026-12-07T22:00:00Z", "", 1800)
			readReply(t, w, []any{self, wrong, running})
		case "2":
			other := readEntry(4, "2026-09-10T07:00:00+0200", "2026-09-10T12:30:00+0200", 19800)
			other["project"], other["activity"] = 42, 13
			other["user"] = map[string]any{"id": 8, "name": "private-coworker"}
			other["description"] = "private-description"
			free := readEntry(5, "2026-10-10T07:00:00+0200", "2026-10-10T08:00:00+0200", 3600)
			free["billable"] = false
			readReply(t, w, []any{other, free})
		default:
			t.Errorf("unexpected page: %v", q)
		}
	})
	result := runReadCLI(t, tr, false, "budget", "42")
	b := readData[budgetResponse](t, result)
	if b.Scope != "all_visible_users" || b.Warning != "" || b.Project.ID != 42 || b.Budget == nil || *b.Budget != 144000 || b.Consumed != 34200 || b.Total != 37800 || b.NonBillable != 3600 ||
		b.Remaining == nil || *b.Remaining != 109800 || b.Overrun != 0 || b.Percent == nil || math.Abs(*b.Percent-23.75) > 0.01 {
		t.Fatalf("wrong team totals: %s", result.stdout)
	}
	plain := runReadCLI(t, tr, false, "budget", "--project", "42", "--plain")
	for _, fragment := range []string{"Atlas", "40h00", "9h30", "30h30"} {
		if plain.exit != 0 || !strings.Contains(plain.stdout, fragment) {
			t.Errorf("missing %q in %+v", fragment, plain)
		}
	}
	if strings.Contains(result.stdout+plain.stdout+plain.stderr, "private-") {
		t.Error("personal entry fields leaked into project budget")
	}
}

func TestBudgetMonthlyOverrun(t *testing.T) {
	tr := budgetServer(t, `{"id":42,"name":"Atlas","timeBudget":1800,"budgetType":"month","start":"2026-10-01","end":"2026-11-30"}`, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("begin") != "2026-12-01T00:00:00" || q.Get("end") != "2026-12-31T23:59:59" {
			t.Errorf("wrong calendar month: %v", q)
		}
		prev := readEntry(21, "2026-11-30T22:30:00Z", "2026-11-30T23:30:00Z", 3600)
		first := readEntry(22, "2026-11-30T23:00:00Z", "2026-12-01T00:00:00Z", 3600)
		first["user"] = 8
		next := readEntry(23, "2026-12-31T23:00:00Z", "2027-01-01T00:00:00Z", 3600)
		readReply(t, w, []any{prev, first, next})
	})
	result := runReadCLI(t, tr, false, "budget", "42", "--json")
	data := readData[map[string]any](t, result)
	if data["period"] != "2026-12" || data["project_start"] != "2026-10-01" || data["project_end"] != "2026-11-30" || data["project_days_remaining"] != -8.0 {
		t.Fatal(result.stdout)
	}
	b := readData[budgetResponse](t, result)
	if b.Consumed != 3600 || b.Remaining == nil || *b.Remaining != 0 || b.Overrun != 1800 || b.Percent == nil || *b.Percent != 200 {
		t.Fatalf("wrong monthly overrun: %s", result.stdout)
	}
}

func TestBudgetUnsetAndUncertainVisibility(t *testing.T) {
	tr := budgetServer(t, `{"id":42,"name":"Atlas","timeBudget":0}`, func(w http.ResponseWriter, r *http.Request) {
		readReply(t, w, []any{readEntry(21, "2026-12-05T07:00:00Z", "2026-12-05T08:00:00Z", 3600)})
	})
	result := runReadCLI(t, tr, false, "budget", "42")
	b := readData[budgetResponse](t, result)
	if b.Consumed != 3600 || b.Total != 3600 || b.Warning == "" {
		t.Fatalf("expected visible total with scope warning: %s", result.stdout)
	}
	data := readData[map[string]any](t, result)
	for _, key := range []string{"budget_seconds", "remaining_seconds", "consumed_percent", "overrun_seconds"} {
		if v, ok := data[key]; !ok || v != nil {
			t.Errorf("%s should be null: %s", key, result.stdout)
		}
	}
}

func TestBudgetHiddenOrIncomplete(t *testing.T) {
	hidden := budgetServer(t, `{"id":42,"name":"Atlas"}`, nil)
	runReadCLI(t, hidden, false, "budget", "42").envelope(t, "forbidden")
	tr := budgetServer(t, `{"id":42,"name":"Atlas","timeBudget":7200}`, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("X-Total-Pages", "2")
			readReply(t, w, []any{readEntry(21, "2026-12-05T07:00:00Z", "2026-12-05T08:00:00Z", 3600)})
			return
		}
		w.WriteHeader(503)
	})
	err := runReadCLI(t, tr, false, "budget", "42").envelope(t, "api_error")
	if len(err.Data) > 0 || !*err.Retryable {
		t.Fatalf("incomplete budget: %+v", err)
	}
}

func TestBudgetInvalidInputsNeverProduceBalance(t *testing.T) {
	for _, test := range []struct {
		name, project, code string
		entries             []any
	}{
		{"wrong project", `{"id":43,"timeBudget":60}`, "invalid_response", nil},
		{"unsupported period", `{"id":42,"timeBudget":60,"budgetType":"unknown"}`, "invalid_response", nil},
		{"missing duration", `{"id":42,"timeBudget":60}`, "invalid_response", []any{
			map[string]any{"id": 21, "project": 42, "user": 8, "billable": true, "begin": "2026-12-05T07:00:00Z", "end": "2026-12-05T07:01:00Z"},
		}},
		{"missing billing status", `{"id":42,"timeBudget":60}`, "invalid_response", []any{
			map[string]any{"id": 21, "project": 42, "user": 8, "duration": 60, "begin": "2026-12-05T07:00:00Z", "end": "2026-12-05T07:01:00Z"},
		}},
		{"duplicate ID", `{"id":42,"timeBudget":60}`, "pagination", []any{
			readEntry(21, "2026-12-05T07:00:00Z", "2026-12-05T07:01:00Z", 60),
			readEntry(21, "2026-12-05T07:00:00Z", "2026-12-05T07:01:00Z", 60),
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			tr := budgetServer(t, test.project, func(w http.ResponseWriter, r *http.Request) { readReply(t, w, test.entries) })
			response := runReadCLI(t, tr, false, "budget", "42").envelope(t, test.code)
			if len(response.Data) > 0 {
				t.Errorf("unreliable balance: %s", response.Data)
			}
		})
	}
}

func TestBudgetProjectResolution(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dir := range []string{".git", ".kimai"} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(".kimai/config.json", []byte(`{"project":42,"activity":12}`), 0600); err != nil {
		t.Fatal(err)
	}
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/projects":
			if q := r.URL.Query(); q.Get("visible") != "3" || q.Get("ignoreDates") != "1" {
				t.Errorf("historical budget lookup: %s", r.URL)
			}
			fmt.Fprint(w, `[{"id":42,"name":"Atlas"},{"id":43,"name":"Apollo","parentTitle":"First"},{"id":44,"name":"Apollo","parentTitle":"Second"}]`)
		case "/projects/42":
			fmt.Fprint(w, `{"id":42,"name":"Atlas","timeBudget":7200}`)
		case "/timesheets":
			if r.URL.Query().Has("activity") || r.URL.Query().Get("user") != "all" {
				t.Errorf("wrong scope: %s", r.URL)
			}
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	for _, args := range [][]string{{"budget"}, {"budget", "atlas"}} {
		got := readData[budgetResponse](t, runReadCLI(t, tr, false, args...))
		if got.Project.ID != 42 || got.Consumed != 0 || got.Remaining == nil || *got.Remaining != 7200 {
			t.Errorf("bad project or empty budget: %+v", got)
		}
	}
	amb := runReadCLI(t, tr, false, "budget", "Apollo").envelope(t, "ambiguous")
	if !strings.Contains(string(amb.Data), "First") || !strings.Contains(string(amb.Data), "Second") {
		t.Errorf("missing candidates: %s", amb.Data)
	}
	runReadCLI(t, tr, false, "budget", "42", "--project", "43").envelope(t, "usage")
}

func TestBudgetOfflineDiscovery(t *testing.T) {
	t.Setenv("KIMAI_URL", "offline")
	t.Setenv("KIMAI_TOKEN", readTestToken)
	catalog := readData[[]specification](t, runReadCLI(t, nil, false, "commands", "--json"))
	help := readData[specification](t, runReadCLI(t, nil, false, "budget", "--help", "--agent"))
	if !slices.ContainsFunc(catalog, func(s specification) bool { return s.Command == "kimai budget" }) || help.Command != "kimai budget" || help.Constraints == "" || help.Examples == "" || !slices.ContainsFunc(help.Flags, func(f flagInfo) bool { return f.Name == "project" }) {
		t.Fatalf("incomplete budget discovery: %+v", help)
	}
}
