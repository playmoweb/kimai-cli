package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/output"
)

func TestProjectCurrentFromSubdirectory(t *testing.T) {
	var writes atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		writes.Add(1)
		expectWrite(t, r, "PATCH", "/projects/42", `{"visible":false}`)
		fmt.Fprint(w, `{"id":42,"visible":false}`)
	})
	if err := os.Mkdir("app", 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir("app")
	runReadCLI(t, tr, false, "project", "edit", "--current", "--visible=false").envelope(t, "configuration")
	runReadCLI(t, tr, false, "config", "project", "42").envelope(t, "")
	runReadCLI(t, tr, false, "project", "edit", "83", "--current", "--visible=false").envelope(t, "usage")
	runReadCLI(t, tr, false, "project", "edit", "--visible=false").envelope(t, "usage")
	if writes.Load() != 0 {
		t.Fatal("an absent, implicit or contradictory target caused a write")
	}
	runReadCLI(t, tr, false, "project", "edit", "--current", "--visible=false").envelope(t, "")
	if writes.Load() != 1 {
		t.Fatalf("want exactly one update to the configured project, got %d", writes.Load())
	}
}

func TestProjectEditByNameIncludesHiddenAndExpired(t *testing.T) {
	var writes atomic.Int32
	// The timesheet write fixture restricts its project selector to visible
	// projects. Here the management command must request every accessible one.
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/users/me":
			fmt.Fprint(w, `{"id":7,"username":"alice","timezone":"Europe/Paris"}`)
		case "GET /api/projects":
			q := r.URL.Query()
			if q.Get("visible") != "3" || q.Get("ignoreDates") != "1" {
				t.Errorf("missing management filters: %s", r.URL)
			}
			fmt.Fprint(w, `[{"id":41,"name":"Atlas","visible":true,"parentTitle":"Acme"},{"id":42,"name":"Atlas","visible":false,"parentTitle":"Bravo"},{"id":43,"name":"Archive","visible":false,"end":"2020-01-01"}]`)
		case "PATCH /api/projects/43":
			writes.Add(1)
			expectWrite(t, r, "PATCH", "/api/projects/43", `{"visible":true}`)
			fmt.Fprint(w, `{"id":43,"name":"Archive","visible":true,"end":"2020-01-01"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("KIMAI_URL", server.URL)
	t.Setenv("KIMAI_TOKEN", readTestToken)
	tr := server.Client().Transport
	amb := runReadCLI(t, tr, false, "project", "edit", "Atlas", "--visible", "--json").envelope(t, "ambiguous")
	var options []kimai.Option
	if err := json.Unmarshal(amb.Data, &options); err != nil || len(options) != 2 || options[0].ID != 41 || options[0].ParentTitle != "Acme" || options[1].ID != 42 || options[1].ParentTitle != "Bravo" {
		t.Fatalf("incomplete choices: %s (%v)", amb.Data, err)
	}
	if writes.Load() != 0 {
		t.Fatal("ambiguous selector caused a write")
	}
	reactivated := readData[kimai.Option](t, runReadCLI(t, tr, false, "project", "edit", "archive", "--visible=true"))
	if writes.Load() != 1 || reactivated.ID != 43 || reactivated.Visible == nil || !*reactivated.Visible || reactivated.End != "2020-01-01" {
		t.Fatalf("unexpected reactivation: %+v, writes: %d", reactivated, writes.Load())
	}
}

func TestProjectsCanReadProjectNamedEdit(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/projects":
			fmt.Fprint(w, `[{"id":83,"name":"edit","visible":true}]`)
		case "/projects/83":
			fmt.Fprint(w, `{"id":83,"name":"edit","visible":true}`)
		default:
			t.Errorf("unexpected read %s", r.URL)
		}
	})
	project := readData[projectView](t, runReadCLI(t, tr, false, "projects", "edit"))
	if project.ID != 83 || project.Name != "edit" {
		t.Fatalf("unexpected project: %+v", project)
	}
}

func TestProjectEditOfflineCatalogAndHelp(t *testing.T) {
	t.Setenv("KIMAI_URL", "offline")
	t.Setenv("KIMAI_TOKEN", readTestToken)
	catalog := readData[[]specification](t, runReadCLI(t, nil, false, "commands", "--json"))
	for _, test := range []struct {
		command string
		flag    string
	}{
		{"kimai edit", "duration"},
		{"kimai project edit", "current"},
	} {
		index := slices.IndexFunc(catalog, func(s specification) bool { return s.Command == test.command })
		if index < 0 {
			t.Fatalf("missing %s from catalog", test.command)
		}
		args := append(strings.Fields(test.command)[1:], "--help", "--agent")
		help := readData[specification](t, runReadCLI(t, nil, false, args...))
		for _, spec := range []specification{catalog[index], help} {
			if spec.Command != test.command || !slices.ContainsFunc(spec.Flags, func(f flagInfo) bool { return f.Name == test.flag }) {
				t.Errorf("wrong description for %s: %+v", test.command, spec)
			}
			if (test.command == "kimai project edit") != strings.Contains(spec.Recovery["write_unconfirmed"], "projet") {
				t.Errorf("wrong recovery for %s: %+v", test.command, spec.Recovery)
			}
		}
	}
}

func TestProjectCreateLostResponseDoesNotReplay(t *testing.T) {
	var writes atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		expectWrite(t, r, "POST", "/projects", `{"name":"Atlas","customer":7}`)
		writes.Add(1)
		panic(http.ErrAbortHandler) // The server received the POST, then disconnected.
	})
	result := runReadCLI(t, tr, false, "project", "create", "Atlas", "--client", "7")
	envelope := result.envelope(t, "creation_unconfirmed")
	var failure output.Result
	if err := json.Unmarshal([]byte(result.stdout), &failure); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 1 || result.exit != 5 || *envelope.Retryable || !strings.Contains(failure.Hint, "kimai projects --all") {
		t.Fatalf("unexpected creation recovery: %+v (writes %d)", result, writes.Load())
	}
}

func TestProjectUnknownAction(t *testing.T) {
	t.Setenv("KIMAI_URL", "offline")
	for _, args := range [][]string{{"project", "delete", "42"}, {"project", "rate", "edit", "42"}} {
		runReadCLI(t, nil, false, args...).envelope(t, "usage")
	}
}

func TestProjectEditDeniedBudget(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		expectWrite(t, r, "PATCH", "/projects/42", `{"budget":"30"}`)
		w.WriteHeader(http.StatusForbidden)
	})
	res := runReadCLI(t, tr, false, "project", "edit", "42", "--budget", "30")
	res.envelope(t, "forbidden")
	if res.exit != 4 {
		t.Fatalf("unexpected exit code %d", res.exit)
	}
}
