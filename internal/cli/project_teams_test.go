package cli

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/playmoweb/kimai-cli/internal/kimai"
)

func TestProjectTeamAssignment(t *testing.T) {
	var assigned atomic.Bool
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/42":
			fmt.Fprint(w, `{"id":42,"name":"Atlas","visible":true}`)
		case "POST /teams/8/projects/42":
			assigned.Store(true)
			fmt.Fprint(w, `{"id":8,"projects":[{"id":43},{"id":42}],"members":[{"user":9}]}`)
		case "DELETE /teams/8/projects/42":
			assigned.Store(false)
			fmt.Fprint(w, `{"id":8,"projects":[{"id":43}]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})
	run := func(action string, flags ...string) readOutput {
		return runReadCLI(t, tr, false, append([]string{"project", "team", action, "42", "--team", "8"}, flags...)...)
	}
	got := readData[kimai.ProjectTeamAccess](t, run("add"))
	if !got.Assigned || got.ProjectID != 42 || got.TeamID != 8 || !assigned.Load() {
		t.Fatalf("unexpected assignment: %+v", got)
	}
	run("remove").envelope(t, "confirmation_required")
	if !assigned.Load() {
		t.Fatal("team removed before confirmation")
	}
	got = readData[kimai.ProjectTeamAccess](t, run("remove", "--yes"))
	if got.Assigned || got.ProjectID != 42 || got.TeamID != 8 || assigned.Load() {
		t.Fatalf("unexpected removal: %+v", got)
	}
}

func TestProjectTeamRejectsIncompleteReceipt(t *testing.T) {
	for _, response := range []string{`{"id":8}`, `{"id":8,"projects":[{"id":42}]}`, `{"id":7,"projects":[]}`} {
		tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.Method + " " + r.URL.Path {
			case "GET /projects/42":
				fmt.Fprint(w, `{"id":42,"name":"Atlas","visible":true}`)
			case "DELETE /teams/8/projects/42":
				fmt.Fprint(w, response)
			default:
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			}
		})
		runReadCLI(t, tr, false, "project", "team", "remove", "42", "--team", "8", "--yes").envelope(t, "write_unconfirmed")
	}
}

func TestProjectTeamDenied(t *testing.T) {
	var writes atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/42":
			fmt.Fprint(w, `{"id":42,"name":"Atlas","visible":true}`)
		case "POST /teams/8/projects/42":
			writes.Add(1)
			http.Error(w, "Forbidden", http.StatusForbidden)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
	})
	response := runReadCLI(t, tr, false, "project", "team", "add", "42", "--team", "8")
	response.envelope(t, "forbidden")
	if response.exit != 4 || writes.Load() != 1 {
		t.Errorf("unexpected exit %d, writes %d", response.exit, writes.Load())
	}
}
