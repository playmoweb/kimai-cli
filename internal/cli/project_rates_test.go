package cli

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/playmoweb/kimai-cli/internal/kimai"
)

func TestProjectRateLifecycle(t *testing.T) {
	const general = `{"id":11,"rate":105,"isFixed":false,"internalRate":null,"user":null}`
	const specific = `{"id":12,"rate":135.5,"isFixed":true,"internalRate":0,"user":{"id":7,"username":"alice"}}`
	var created, removed int
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/42":
			fmt.Fprint(w, `{"id":42,"name":"Atlas"}`)
		case "POST /projects/42/rates":
			created++
			expectWrite(t, r, "POST", "/projects/42/rates", `{"rate":135.5,"isFixed":true,"internalRate":0,"user":7}`)
			fmt.Fprint(w, specific)
		case "GET /projects/42/rates":
			if created > removed {
				fmt.Fprintf(w, "[%s,%s]", general, specific)
			} else {
				fmt.Fprintf(w, "[%s]", general)
			}
		case "DELETE /projects/42/rates/12":
			removed++
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	run := func(args ...string) readOutput {
		return runReadCLI(t, tr, false, append([]string{"project", "rate"}, args...)...)
	}
	rate := readData[kimai.ProjectRate](t, run("add", "42", "--rate", "135.5", "--user", "7", "--fixed", "--internal-rate", "0"))
	if created != 1 || rate.ID != 12 || rate.User == nil || rate.User.ID != 7 || rate.InternalRate == nil || *rate.InternalRate != 0 {
		t.Fatalf("unexpected created rate: %+v", rate)
	}
	got := run("list", "42", "--plain")
	if got.exit != 0 || !strings.Contains(got.stdout, "forfait par saisie") || !strings.Contains(got.stdout, "horaire") {
		t.Fatalf("rate listing: %+v", got)
	}
	run("remove", "42", "--rate-id", "12").envelope(t, "confirmation_required")
	if removed != 0 {
		t.Fatal("sent DELETE before confirmation")
	}
	run("remove", "42", "--rate-id", "12", "--yes").envelope(t, "")
	remaining := readData[[]kimai.ProjectRate](t, run("list", "42"))
	if removed != 1 || len(remaining) != 1 || remaining[0].ID != 11 {
		t.Fatalf("remaining rates: %+v", remaining)
	}
}

func TestProjectRateAddChecksResultAndZero(t *testing.T) {
	for _, tc := range []struct {
		name, response, code string
	}{
		{"zero", `{"id":12,"rate":0,"isFixed":false,"user":null}`, ""},
		{"wrong amount", `{"id":12,"rate":90,"isFixed":false,"user":null}`, "write_mismatch"},
		{"missing amount", `{"id":12,"isFixed":false}`, "creation_unconfirmed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == "/projects/42" {
					fmt.Fprint(w, `{"id":42,"name":"Atlas"}`)
					return
				}
				expectWrite(t, r, "POST", "/projects/42/rates", `{"rate":0,"isFixed":false}`)
				posts++
				fmt.Fprint(w, tc.response)
			})
			runReadCLI(t, tr, false, "project", "rate", "add", "42", "--rate", "0").envelope(t, tc.code)
			if posts != 1 {
				t.Fatalf("sent %d rate creations", posts)
			}
		})
	}
}
