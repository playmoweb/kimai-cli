package cli

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/playmoweb/kimai-cli/internal/kimai"
)

func TestProjectCommentLifecycle(t *testing.T) {
	const message = "Recette validée"
	var exists, pinned atomic.Bool
	var toggles atomic.Int32
	comment := func() map[string]any {
		return map[string]any{
			"id": 15, "message": message, "pinned": pinned.Load(), "createdAt": "2026-12-11T12:30:00+0100",
			"createdBy": map[string]any{"id": 7, "username": "alice"},
		}
	}
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/42":
			fmt.Fprint(w, `{"id":42,"name":"Atlas","visible":true}`)
		case "GET /projects/42/comments":
			if exists.Load() {
				readReply(t, w, []any{comment()})
			} else {
				fmt.Fprint(w, "[]")
			}
		case "POST /projects/42/comments":
			expectWrite(t, r, "POST", "/projects/42/comments", `{"message":"Recette validée","pinned":true}`)
			exists.Store(true)
			pinned.Store(true)
			readReply(t, w, comment())
		case "PATCH /projects/42/comments/15/pin":
			toggles.Add(1)
			pinned.Store(!pinned.Load())
			readReply(t, w, comment())
		case "DELETE /projects/42/comments/15":
			exists.Store(false)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})
	run := func(action string, flags ...string) readOutput {
		return runReadCLI(t, tr, false, append([]string{"project", "comment", action, "42"}, flags...)...)
	}
	if data := run("list").envelope(t, "").Data; string(data) != "[]" {
		t.Fatalf("want empty list, got %s", data)
	}
	created := readData[kimai.ProjectComment](t, run("add", "--message", message, "--pinned"))
	if created.ID != 15 || created.Pinned == nil || !*created.Pinned || created.CreatedBy.Username != "alice" {
		t.Fatalf("unexpected comment: %+v", created)
	}
	run("unpin", "--comment", "15").envelope(t, "")
	run("pin", "--comment", "15").envelope(t, "")
	run("pin", "--comment", "15").envelope(t, "")
	if toggles.Load() != 2 || !pinned.Load() {
		t.Fatal("duplicate pin changed an already pinned comment")
	}
	run("pin", "--comment", "38").envelope(t, "not_found")
	plain := runReadCLI(t, tr, true, "project", "comment", "list", "42")
	if plain.exit != 0 || !strings.Contains(plain.stdout, "épinglé") || !strings.Contains(plain.stdout, message) {
		t.Errorf("unreadable list: %+v", plain)
	}
	run("delete", "--comment", "15").envelope(t, "confirmation_required")
	if !exists.Load() {
		t.Fatal("comment deleted before confirmation")
	}
	run("delete", "--comment", "15", "--yes").envelope(t, "")
	if exists.Load() {
		t.Fatal("confirmed deletion missing")
	}
}

func TestProjectCommentPinLostResponse(t *testing.T) {
	var calls atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/42":
			fmt.Fprint(w, `{"id":42,"name":"Atlas","visible":true}`)
		case "GET /projects/42/comments":
			fmt.Fprintf(w, `[{"id":15,"message":"Recette","pinned":%t}]`, calls.Load() > 0)
		case "PATCH /projects/42/comments/15/pin":
			calls.Add(1)
			fmt.Fprint(w, `{"id":`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	})
	args := []string{"project", "comment", "pin", "42", "--comment", "15"}
	runReadCLI(t, tr, false, args...).envelope(t, "write_unconfirmed")
	runReadCLI(t, tr, false, args...).envelope(t, "")
	if calls.Load() != 1 {
		t.Fatalf("toggle sent %d times", calls.Load())
	}
}
