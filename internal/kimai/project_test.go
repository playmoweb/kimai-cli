package kimai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProjectWithoutBudgetAccess(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/work/api/projects/42" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		io.WriteString(w, `{"id":42,"name":"Atlas","customer":12,"parentTitle":"Acme","visible":false,"start":null,"end":"2026-12-01T00:00:00+0100"}`)
	})
	p, err := c.Project(t.Context(), 42)
	if err != nil || p.ID != 42 || p.Customer.Name != "Acme" || p.Visible == nil || *p.Visible || p.Start != "" || p.End != "2026-12-01T00:00:00+0100" {
		t.Fatalf("unexpected project: %+v, %v", p, err)
	}
	b, err := c.ProjectBudget(t.Context(), 42)
	assertFailure(t, err, "forbidden", false)
	if b.ID != p.ID || b.End != p.End || b.TimeBudget != nil {
		t.Fatalf("readable project details should survive a hidden budget: %+v", b)
	}
}

func TestProjectInvalidIdentity(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"id":43,"name":"Atlas","timeBudget":60,"end":"2026-12-01"}`)
	})
	p, err := c.Project(t.Context(), 42)
	assertFailure(t, err, "invalid_response", false)
	b, err := c.ProjectBudget(t.Context(), 42)
	assertFailure(t, err, "invalid_response", false)
	if p.ID != 0 || b.ID != 0 {
		t.Fatal("returned a different project's details")
	}
}

func TestProjectPagination(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/work/api/projects" || q.Get("ignoreDates") != "1" || q.Get("visible") != "3" {
			t.Errorf("project filters lost: %s", r.URL)
		}
		w.Header().Set("X-Total-Pages", "2")
		w.Header().Set("X-Total-Count", "2")
		fmt.Fprintf(w, `[{"id":%s,"visible":true,"start":"2026-01-01","end":null}]`, q.Get("page"))
	})
	items, err := c.Options(t.Context(), "projects", url.Values{"ignoreDates": {"1"}, "visible": {"3"}})
	if err != nil || len(items) != 2 || items[0].ID != 1 || items[1].ID != 2 || items[1].Start != "2026-01-01" || items[1].End != "" || items[1].Visible == nil || !*items[1].Visible {
		t.Fatalf("projects: %+v, %v", items, err)
	}
}

func TestProjectsWithoutPageCount(t *testing.T) {
	projects := make([]Option, 203)
	for i := range projects {
		projects[i].ID = i + 1
	}
	for _, tc := range []struct {
		name, total       string
		first, full, want int
	}{
		{"ignores pagination", "", 203, 0, 203},
		{"full page without counts", "", 200, 203, 203},
		{"exact page without counts", "", 200, 200, 200},
		{"smaller collection on retry", "", 200, 199, 0},
		{"known incomplete page", "201", 200, 0, 0},
		{"known complete page", "200", 200, 0, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if q.Get("visible") != "3" || q.Get("ignoreDates") != "1" {
					t.Errorf("lost project filters: %s", r.URL)
				}
				n := tc.first
				if calls.Add(1) == 1 {
					if q.Get("page") != "1" || q.Get("size") != "200" {
						t.Errorf("wrong page size: %s", r.URL)
					}
				} else {
					if q.Has("page") || q.Has("size") || tc.full == 0 {
						t.Errorf("unexpected retry: %s", r.URL)
					}
					n = tc.full
				}
				if tc.total != "" {
					w.Header().Set("X-Total-Count", tc.total)
				}
				if err := json.NewEncoder(w).Encode(projects[:n]); err != nil {
					t.Error(err)
				}
			})
			items, err := c.Options(t.Context(), "projects", url.Values{"visible": {"3"}, "ignoreDates": {"1"}})
			if tc.want == 0 {
				assertFailure(t, err, "pagination", false)
				if items != nil {
					t.Fatal("possibly incomplete projects returned")
				}
			} else if err != nil || len(items) != tc.want {
				t.Fatalf("want %d projects, got %d: %v", tc.want, len(items), err)
			}
			if calls.Load() != 1 && tc.full == 0 || calls.Load() != 2 && tc.full != 0 {
				t.Fatalf("unexpected request count: %d", calls.Load())
			}
		})
	}
}

func TestEntryProjectDatePresence(t *testing.T) {
	for _, tc := range []struct {
		name, project string
		known         bool
		start, end    string
	}{
		{"id", `42`, false, "", ""},
		{"omitted", `{"id":42}`, false, "", ""},
		{"missing end", `{"id":42,"start":"2026-08-01"}`, false, "2026-08-01", ""},
		{"missing start", `{"id":42,"end":null}`, false, "", ""},
		{"null", `{"id":42,"start":null,"end":null}`, true, "", ""},
		{"dated", `{"id":42,"start":"2026-08-01","end":"2026-09-10"}`, true, "2026-08-01", "2026-09-10"},
		{"open", `{"id":42,"start":null,"end":"2026-09-10"}`, true, "", "2026-09-10"},
		{"malformed bound", `{"id":42,"start":false,"end":null}`, false, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(sampleEntry, `"project":42`, `"project":`+tc.project, 1)
			var e Entry
			if err := json.Unmarshal([]byte(raw), &e); err != nil {
				t.Fatal(err)
			}
			p := e.ProjectDetails
			if e.Project.ID != 42 || (p != nil && p.Complete) != tc.known || p == nil && (tc.start != "" || tc.end != "") || p != nil && (p.Start != tc.start || p.End != tc.end) {
				t.Fatalf("unexpected project: %+v, details: %+v", e.Project, p)
			}
			data, err := json.Marshal(e)
			if err != nil || strings.Contains(string(data), "2026-08-01") || strings.Contains(string(data), "2026-09-10") || strings.Contains(string(data), "ProjectDetails") {
				t.Fatalf("raw entry exposed project dates: %s, %v", data, err)
			}
		})
	}
}
