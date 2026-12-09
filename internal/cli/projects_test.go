package cli

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
)

func TestProjectsListVisibilityAndDates(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprintf("all=%t", all), func(t *testing.T) {
			args, visibility, count := []string{"projects"}, "1", 2
			if all {
				args, visibility, count = append(args, "--all"), "3", 3
			}
			tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != "/projects" || q.Get("ignoreDates") != "1" || q.Get("visible") != visibility {
					t.Errorf("unexpected project request %s", r.URL)
				}
				w.Header().Set("X-Total-Pages", "2")
				switch q.Get("page") {
				case "1":
					fmt.Fprint(w, `[{"id":42,"name":"Atlas","visible":true,"customer":3,"parentTitle":"Acme","start":"2026-03-01T00:00:00+0100","end":"2026-11-30T23:59:59-0800"}]`)
				case "2":
					fmt.Fprint(w, `[{"id":43,"name":"Apollo","visible":true,"customer":{"id":9,"name":"Bravo"},"start":"2027-01-01","end":null},{"id":44,"name":"Archive","visible":false,"end":"2026-12-08"}]`)
				default:
					t.Errorf("unexpected page: %s", r.URL)
				}
			})
			rows := readData[[]map[string]any](t, runReadCLI(t, tr, false, args...))
			if len(rows) != count || rows[0]["project_start"] != "2026-03-01" || rows[0]["project_end"] != "2026-11-30" || rows[0]["project_days_remaining"] != float64(-8) || rows[1]["project_start"] != "2027-01-01" {
				t.Fatalf("projects: %v", rows)
			}
			for _, key := range []string{"project_end", "project_days_remaining"} {
				if value, ok := rows[1][key]; !ok || value != nil {
					t.Errorf("%s must be explicitly null: %v", key, rows[1])
				}
			}
			if all && (rows[2]["visible"] != false || rows[2]["project_days_remaining"] != float64(0)) {
				t.Errorf("hidden project: %v", rows[2])
			}
			got := runReadCLI(t, tr, true, args...)
			if got.exit != 0 || got.stderr != "" || strings.Contains(got.stdout, "Archive") != all {
				t.Fatalf("project visibility: %+v", got)
			}
			for _, want := range []string{"Acme", "Atlas", "01/03/2026", "30/11/2026", "Dépassée de 8 j", "Bravo", "Apollo", "01/01/2027", "—"} {
				if !strings.Contains(got.stdout, want) {
					t.Errorf("missing %q in %s", want, got.stdout)
				}
			}
		})
	}
}

func TestProjectsDetailAndHomonyms(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/projects":
			fmt.Fprint(w, `[{"id":42,"name":"Atlas"},{"id":43,"name":"Apollo","parentTitle":"First"},{"id":44,"name":"Apollo","parentTitle":"Second"}]`)
		case "/projects/42":
			fmt.Fprint(w, `{"id":42,"name":"Atlas","parentTitle":"Acme","customer":3,"visible":true,"start":null,"end":"2026-12-09"}`)
		case "/projects/45":
			fmt.Fprint(w, `{"id":45,"name":"Secret","visible":false,"customer":4,"start":null,"end":null}`)
		case "/projects/46":
			fmt.Fprint(w, `{"id":46,"name":"Invalid","end":"bad-date"}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	for _, arg := range []string{"#42", "atlas"} {
		row := readData[projectView](t, runReadCLI(t, tr, false, "projects", arg))
		if row.ID != 42 || row.Customer.Name != "Acme" || row.Start != nil || row.End == nil || *row.End != "2026-12-09" || row.DaysRemaining == nil || *row.DaysRemaining != 1 || row.Warning != "" {
			t.Errorf("bad project: %+v", row)
		}
	}
	got := runReadCLI(t, tr, true, "projects", "42")
	if got.exit != 0 || !strings.Contains(got.stdout, "Dans 1 j") || !strings.Contains(got.stdout, "Visible") || !strings.Contains(got.stdout, "Acme · Atlas") {
		t.Errorf("project: %+v", got)
	}
	runReadCLI(t, tr, false, "projects", "45").envelope(t, "not_found")
	hidden := readData[projectView](t, runReadCLI(t, tr, false, "projects", "45", "--all"))
	if hidden.Visible == nil || *hidden.Visible || hidden.ID != 45 {
		t.Errorf("hidden project: %+v", hidden)
	}
	invalid := readData[projectView](t, runReadCLI(t, tr, false, "projects", "46"))
	if !strings.Contains(invalid.Warning, "#46") || invalid.DaysRemaining != nil {
		t.Errorf("invalid date: %+v", invalid)
	}
	amb := runReadCLI(t, tr, false, "projects", "Apollo").envelope(t, "ambiguous")
	if !strings.Contains(string(amb.Data), "First") || !strings.Contains(string(amb.Data), "Second") {
		t.Errorf("missing candidates: %s", amb.Data)
	}
}

func TestProjectsEmptyAndDiscovery(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "[]")
	})
	if got := runReadCLI(t, tr, false, "projects").envelope(t, ""); string(got.Data) != "[]" {
		t.Fatalf("empty list: %s", got.Data)
	}
	t.Setenv("KIMAI_URL", "offline")
	catalog := readData[[]specification](t, runReadCLI(t, nil, false, "commands", "--json"))
	help := readData[specification](t, runReadCLI(t, nil, false, "projects", "--help", "--agent"))
	if !slices.ContainsFunc(catalog, func(s specification) bool { return s.Command == "kimai projects" }) || help.Command != "kimai projects" || help.Constraints == "" || help.Examples == "" || !slices.ContainsFunc(help.Flags, func(f flagInfo) bool { return f.Name == "all" }) {
		t.Fatalf("incomplete projects discovery: %+v", help)
	}
}

func TestProjectSelectorLabel(t *testing.T) {
	a := app{now: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)}
	option := kimai.Option{ID: 42, ParentTitle: "Acme", Name: "Atlas", Start: "2026-03-01", End: "2026-11-30"}
	label, detail := a.optionLabel(projectKind, option)
	if label != "#42  Acme · Atlas" || detail != "01/03/2026 → 30/11/2026 · Dépassée de 9 j" {
		t.Errorf("unexpected project option: %q, %q", label, detail)
	}
	if got, extra := a.optionLabel("une activité", option); got != label || extra != "" {
		t.Errorf("unexpected activity option: %q, %q", got, extra)
	}
}

func TestProjectSelectionUsesEntryDate(t *testing.T) {
	const projects = `[{"id":42,"name":"Atlas","visible":true,"start":"2026-03-01","end":"2026-11-30"},{"id":43,"name":"Apollo","visible":false}]`
	var writes atomic.Int32
	tr := writeServerWithProjects(t, projects, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /timesheets/142":
			readReply(t, w, writeFixture(142))
		case "POST /timesheets":
			writes.Add(1)
			expectWrite(t, r, "POST", "/timesheets", `{"project":42,"activity":12,"begin":"2026-03-01T09:00:00","end":"2026-03-01T10:30:00"}`)
			readReply(t, w, readEntry(142, "2026-03-01T08:00:00Z", "2026-03-01T09:30:00Z", 5400))
		case "PATCH /timesheets/142":
			writes.Add(1)
			expectWrite(t, r, "PATCH", "/timesheets/142", `{"begin":"2026-11-30T09:00:00","end":"2026-11-30T10:30:00"}`)
			readReply(t, w, readEntry(142, "2026-11-30T08:00:00Z", "2026-11-30T09:30:00Z", 5400))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
	})
	runReadCLI(t, tr, false, "add", "Atlas", "--activity", "Dev", "--date", "2026-03-01", "--duration", "90m").envelope(t, "")
	runReadCLI(t, tr, false, "edit", "142", "--project", "42", "--date", "2026-11-30").envelope(t, "")
	for _, args := range [][]string{
		{"add", "Atlas", "--activity", "Dev", "--date", "2026-02-28", "--duration", "90m"},
		{"add", "42", "--activity", "12", "--date", "2026-12-01", "--duration", "90m"},
		{"add", "Apollo", "--activity", "Design", "--date", "2026-03-01", "--duration", "90m"},
		{"edit", "142", "--project", "42", "--date", "2026-12-01"},
		{"start", "42", "--activity", "Dev"},
	} {
		runReadCLI(t, tr, false, args...).envelope(t, "not_found")
	}
	if writes.Load() != 2 {
		t.Errorf("unexpected number of writes: %d", writes.Load())
	}
}

func TestNarrowProjectList(t *testing.T) {
	a := app{now: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)}
	rows := []projectView{a.projectView(kimai.Option{
		ID: 42, Name: "Tableau de bord\u202e pour les projets\u2028 de maintenance", ParentTitle: "Acme\u2029", Visible: new(true),
		Start: "2026-03-01", End: "2026-11-30",
	})}
	for _, width := range []int{0, 80, 180} {
		text := projectTable(rows, width)
		if strings.ContainsAny(text, "\u202e\u2028\u2029") || !strings.Contains(text, "maintenance") ||
			!strings.Contains(text, "Dépassée de 9 j") || strings.Contains(text, "\n  01/03/2026 → 30/11/2026") != (width == 80) {
			t.Errorf("width %d: %q", width, text)
		}
	}
}
