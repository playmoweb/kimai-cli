package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// Use a private checkout and an HTTPS test instance. The handler supplied by
// each scenario sees every mutation and decides what the server actually saves.
func writeServer(t *testing.T, handle http.HandlerFunc) http.RoundTripper {
	t.Helper()
	return writeServerWithProjects(t, `[{"id":42,"name":"Atlas","customer":3},{"id":43,"name":"Apollo","customer":4}]`, handle)
}

func writeServerWithProjects(t *testing.T, projects string, handle http.HandlerFunc) http.RoundTripper {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer "+readTestToken || !strings.HasPrefix(r.URL.Path, "/api/") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/api")
		switch r.Method + " " + r.URL.Path {
		case "GET /users/me":
			fmt.Fprint(w, `{"id":7,"username":"alice","timezone":"Europe/Paris"}`)
		case "GET /config/timesheet":
			fmt.Fprint(w, `{"defaultBeginTime":"09:00:00","activeEntriesHardLimit":1}`)
		case "GET /projects":
			if q := r.URL.Query(); q.Get("ignoreDates") != "1" || q.Get("visible") != "1" {
				t.Errorf("selection should be based on the entry day: %s", r.URL)
			}
			fmt.Fprint(w, projects)
		case "GET /activities":
			switch r.URL.Query().Get("project") {
			case "42":
				fmt.Fprint(w, `[{"id":12,"name":"Dev","project":42}]`)
			case "43":
				fmt.Fprint(w, `[{"id":13,"name":"Design","project":43}]`)
			default:
				t.Errorf("unscoped activity lookup: %s", r.URL)
			}
		case "GET /tags/find":
			fmt.Fprint(w, `[{"id":28,"name":"backend"}]`)
		default:
			handle(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("KIMAI_URL", server.URL)
	t.Setenv("KIMAI_TOKEN", readTestToken)
	return server.Client().Transport
}

func expectWrite(t *testing.T, r *http.Request, method, path, expectedJSON string) {
	t.Helper()
	if r.Method != method || r.URL.Path != path {
		t.Errorf("want %s %s, got %s %s", method, path, r.Method, r.URL)
	}
	if expectedJSON == "" {
		return
	}
	var got, want map[string]any
	if err := json.Unmarshal([]byte(expectedJSON), &want); err != nil {
		t.Error(err)
	}
	if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
		t.Error(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s %s body %+v, want %+v", method, path, got, want)
	}
}

func writeFixture(id int) map[string]any {
	return readEntry(id, "2026-12-07T08:00:00Z", "2026-12-07T09:30:00Z", 5400)
}

func TestWriteAddAllFormats(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
	}{
		{"interval", []string{"Atlas", "--activity", "Dev", "--from", "09:00", "--to", "10:30"}},
		{"duration", []string{"--project", "42", "--activity", "12", "--from", "09:00", "--duration", "1h30"}},
		{"default begin and repository", []string{"--duration", "90m"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var writes atomic.Int32
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				writes.Add(1)
				expectWrite(t, r, "POST", "/timesheets", `{"project":42,"activity":12,"begin":"2026-12-07T09:00:00","end":"2026-12-07T10:30:00"}`)
				readReply(t, w, writeFixture(142))
			})
			if test.name == "default begin and repository" {
				if err := os.Mkdir(".kimai", 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(".kimai/config.json", []byte(`{"project":42,"activity":12}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			args := append([]string{"add", "--date", "yesterday"}, test.args...)
			data := readData[struct {
				ID, Duration int
				End          string
			}](t, runReadCLI(t, tr, false, args...))
			if writes.Load() != 1 || data.ID != 142 || data.Duration != 5400 || data.End != "2026-12-07T10:30:00+01:00" {
				t.Fatalf("add sent %d writes and returned %+v", writes.Load(), data)
			}
		})
	}
}

func TestWriteAddCannotSilentlyStartTimerOrReplay(t *testing.T) {
	for _, test := range []struct{ name, code string }{
		{"connection lost", "creation_unconfirmed"}, {"unexpected timer", "write_mismatch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var writes atomic.Int32
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				writes.Add(1)
				expectWrite(t, r, "POST", "/timesheets", `{"project":42,"activity":12,"begin":"2026-12-07T09:00:00","end":"2026-12-07T10:30:00"}`)
				if test.name == "connection lost" {
					// The body has been received, but the client never receives a response.
					panic(http.ErrAbortHandler)
				}
				readReply(t, w, readEntry(142, "2026-12-07T08:00:00Z", "", 0))
			})
			got := runReadCLI(t, tr, false, "add", "Atlas", "--date", "yesterday", "--activity", "Dev", "--duration", "90m").envelope(t, test.code)
			if *got.Retryable || writes.Load() != 1 {
				t.Errorf("%s must not be replayed automatically: writes=%d", test.name, writes.Load())
			}
		})
	}
}

func TestWriteStartRequiresConsentThenChecksActive(t *testing.T) {
	var writes, refreshes atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		created := readEntry(200, "2026-12-07T23:30:00Z", "", 0)
		if r.Method == "GET" && r.URL.Path == "/timesheets/active" {
			if writes.Load() == 0 {
				readReply(t, w, []any{readEntry(142, "2026-12-07T22:30:00Z", "", 0)})
			} else {
				refreshes.Add(1)
				readReply(t, w, []any{created})
			}
			return
		}
		// With limit=1, Kimai stops the previous entry in the same transaction.
		expectWrite(t, r, "POST", "/timesheets", `{"project":42,"activity":12}`)
		writes.Add(1)
		readReply(t, w, created)
	})
	args := []string{"start", "Atlas", "--activity", "Dev"}
	runReadCLI(t, tr, false, args...).envelope(t, "confirmation_required")
	if writes.Load() != 0 {
		t.Fatal("unconfirmed start changed timers")
	}
	type item struct{ ID int }
	result := readData[struct {
		Entry  item
		Active []item
	}](t, runReadCLI(t, tr, false, append(args, "--yes")...))
	if writes.Load() != 1 || refreshes.Load() != 1 || result.Entry.ID != 200 || len(result.Active) != 1 || result.Active[0].ID != 200 {
		t.Fatalf("start: %+v", result)
	}
}

func TestWriteBatchStopReportsPerEntryResults(t *testing.T) {
	var first, second atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /timesheets/active":
			timer := func(id int) map[string]any { return readEntry(id, "2026-12-07T08:00:00Z", "", 0) }
			other := timer(144)
			other["user"] = 8
			readReply(t, w, []any{timer(142), timer(143), other})
		case "PATCH /timesheets/142/stop":
			first.Add(1)
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"message":"Période verrouillée."}`)
		case "PATCH /timesheets/143/stop":
			second.Add(1)
			readReply(t, w, writeFixture(143))
		default:
			t.Errorf("unexpected stop %s %s", r.Method, r.URL)
		}
	})
	runReadCLI(t, tr, false, "stop", "--yes").envelope(t, "ambiguous")
	runReadCLI(t, tr, false, "stop", "144").envelope(t, "not_found")
	runReadCLI(t, tr, false, "stop", "--all").envelope(t, "confirmation_required")
	if first.Load() != 0 || second.Load() != 0 {
		t.Fatal("stopped a timer on an ambiguous or unconfirmed request")
	}
	res := runReadCLI(t, tr, false, "stop", "--all", "--yes")
	failure := res.envelope(t, "partial_failure")
	var rows []stopResult
	if err := json.Unmarshal(failure.Data, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != 142 || rows[0].OK || rows[0].Code != "forbidden" || !strings.Contains(rows[0].Error, "verrouillée") || rows[1].ID != 143 || !rows[1].OK || rows[1].Duration != 5400 {
		t.Errorf("wrong per-ID results: %s", failure.Data)
	}
	if res.exit != 6 || *failure.Retryable || first.Load() != 1 || second.Load() != 1 {
		t.Errorf("wrong status or requests: %+v", res)
	}
}

func TestWriteStopLostResponseChecksOriginalID(t *testing.T) {
	var calls, checks atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /timesheets/active":
			readReply(t, w, []any{readEntry(142, "2026-12-07T08:00:00Z", "", 0)})
		case "PATCH /timesheets/142/stop":
			calls.Add(1)
			panic(http.ErrAbortHandler)
		case "GET /timesheets/142":
			checks.Add(1)
			readReply(t, w, writeFixture(142))
		default:
			t.Errorf("unexpected operation: %s %s", r.Method, r.URL)
		}
	})
	entry := readData[struct{ ID int }](t, runReadCLI(t, tr, false, "stop"))
	if entry.ID != 142 || calls.Load() != 1 || checks.Load() != 1 {
		t.Fatalf("stop requires one patch and one check for 142, got %+v, %d, %d", entry, calls.Load(), checks.Load())
	}
}

func TestWriteOwnershipGuard(t *testing.T) {
	for _, owner := range []string{"different", "missing"} {
		t.Run(owner, func(t *testing.T) {
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				expectWrite(t, r, "GET", "/timesheets/142", "")
				entry := writeFixture(142)
				if owner == "missing" {
					delete(entry, "user")
				} else {
					entry["user"] = 8
				}
				readReply(t, w, entry)
			})
			runReadCLI(t, tr, false, "edit", "142", "--description", "Correction").envelope(t, "forbidden")
			runReadCLI(t, tr, false, "delete", "142", "--yes").envelope(t, "forbidden")
		})
	}
}

func TestWriteEditMinimalPatch(t *testing.T) {
	for _, test := range []struct {
		name     string
		args     []string
		payload  string
		response map[string]any
	}{
		{"new date, same project", []string{"--date", "2026-11-25"}, `{"begin":"2026-11-25T09:00:00","end":"2026-11-25T10:30:00"}`, map[string]any{"begin": "2026-11-25T08:00:00Z", "end": "2026-11-25T09:30:00Z"}},
		{"description", []string{"--description", "Correction login"}, `{"description":"Correction login"}`, map[string]any{"description": "Correction login"}},
		{"duration", []string{"--duration", "2h"}, `{"end":"2026-12-07T11:00:00"}`, map[string]any{"end": "2026-12-07T10:00:00Z", "duration": 7200}},
		{"unbillable", []string{"--billable=false"}, `{"billable":false}`, map[string]any{"billable": false}},
		{"deduplicated tags", []string{"--tags", "backend, backend"}, `{"tags":"backend"}`, map[string]any{"tags": []string{"backend"}}},
		{"clear tags", []string{"--tags="}, `{"tags":""}`, map[string]any{"tags": []string{}}},
		{"project and activity", []string{"--project", "Apollo", "--activity", "Design"}, `{"project":43,"activity":13}`, map[string]any{"project": 43, "activity": 13}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var writes atomic.Int32
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				entry := writeFixture(142)
				if r.Method == "GET" {
					expectWrite(t, r, "GET", "/timesheets/142", "")
				} else {
					expectWrite(t, r, "PATCH", "/timesheets/142", test.payload)
					writes.Add(1)
					for key, value := range test.response {
						entry[key] = value
					}
				}
				readReply(t, w, entry)
			})
			args := append([]string{"edit", "142"}, test.args...)
			data := readData[struct{ ID int }](t, runReadCLI(t, tr, false, args...))
			if writes.Load() != 1 || data.ID != 142 {
				t.Fatalf("edit wrote %d times, returned %+v", writes.Load(), data)
			}
		})
	}
}

func TestWriteEditUnknownTagAndIncompatibleActivity(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		expectWrite(t, r, "GET", "/timesheets/142", "")
		readReply(t, w, writeFixture(142))
	})
	runReadCLI(t, tr, false, "edit", "142", "--tags", "backend,missing").envelope(t, "not_found")
	runReadCLI(t, tr, false, "edit", "142", "--project", "Apollo").envelope(t, "not_found")
}

func TestWriteEditChecksServerResponse(t *testing.T) {
	for _, test := range []struct{ name, code string }{
		{"ignored description", "write_mismatch"},
		{"foreign owner", "write_unconfirmed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var writes atomic.Int32
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				entry := writeFixture(142)
				if r.Method == "GET" {
					expectWrite(t, r, "GET", "/timesheets/142", "")
				} else {
					writes.Add(1)
					expectWrite(t, r, "PATCH", "/timesheets/142", `{"description":"Correction"}`)
					if test.name == "foreign owner" {
						entry["user"] = 8
						entry["description"] = "Correction"
					}
				}
				readReply(t, w, entry)
			})
			res := runReadCLI(t, tr, false, "edit", "142", "--description", "Correction").envelope(t, test.code)
			if *res.Retryable || writes.Load() != 1 {
				t.Fatalf("unexpected retry policy: %+v, %d writes", res, writes.Load())
			}
		})
	}
}

func TestWriteDeleteRequiresConfirmation(t *testing.T) {
	var writes atomic.Int32
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			expectWrite(t, r, "GET", "/timesheets/142", "")
			readReply(t, w, writeFixture(142))
			return
		}
		expectWrite(t, r, "DELETE", "/timesheets/142", "")
		writes.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	runReadCLI(t, tr, false, "delete", "142").envelope(t, "confirmation_required")
	if writes.Load() != 0 {
		t.Fatal("deleted without confirmation")
	}
	res := readData[struct {
		ID      int
		Deleted bool
	}](t, runReadCLI(t, tr, false, "delete", "142", "--yes"))
	if !res.Deleted || res.ID != 142 || writes.Load() != 1 {
		t.Fatalf("delete: %+v, writes: %d", res, writes.Load())
	}
}

func TestEmptySelectorCannotUseSharedDefaults(t *testing.T) {
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
	})
	runReadCLI(t, tr, false, "config", "project", "Atlas", "--activity", "Dev").envelope(t, "")
	for _, args := range [][]string{
		{"add", "", "--duration", "1h"},
		{"add", "--project", "", "--duration", "1h"},
		{"add", "--activity", "  ", "--duration", "1h"},
		{"start", "--project", "  ", "--yes"},
		{"edit", "142", "--activity", "", "--description", "correction"},
		{"add", "--from", "", "--duration", "1h"},
	} {
		runReadCLI(t, tr, false, args...).envelope(t, "usage")
	}
}
