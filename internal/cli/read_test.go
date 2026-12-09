package cli

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const readTestToken = "private-read-test-token"

type readOutput struct {
	exit           int
	stdout, stderr string
}

type readEnvelope struct {
	OK        bool            `json:"ok"`
	Code      string          `json:"code"`
	Retryable *bool           `json:"retryable"`
	Data      json.RawMessage `json:"data"`
}

func (result readOutput) envelope(t *testing.T, wantCode string) readEnvelope {
	t.Helper()
	var got readEnvelope
	if err := json.Unmarshal([]byte(result.stdout), &got); err != nil {
		t.Fatalf("want exactly one JSON document: %v, result %+v", err, result)
	}
	if got.OK != (wantCode == "") || got.Code != wantCode || (result.exit == 0) != got.OK || result.stderr != "" {
		t.Fatalf("want response code %q, got %+v", wantCode, result)
	}
	if wantCode != "" && got.Retryable == nil {
		t.Fatalf("error lacks retryable flag: %s", result.stdout)
	}
	return got
}

func readData[T any](t *testing.T, result readOutput) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(result.envelope(t, "").Data, &v); err != nil {
		t.Fatalf("decode data: %v, result %+v", err, result)
	}
	return v
}

// The clock is Monday in UTC but Tuesday in the test account's timezone.
func runReadCLI(t *testing.T, transport http.RoundTripper, terminal bool, args ...string) readOutput {
	t.Helper()
	var stdout, stderr bytes.Buffer
	a := app{
		ctx: context.Background(), transport: transport, in: strings.NewReader(""),
		out: &stdout, diagnostics: &stderr, ttyIn: terminal, ttyOut: terminal,
		clock: func() time.Time { return time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC) },
	}
	exit := a.run("test", args)
	result := readOutput{exit, stdout.String(), stderr.String()}
	if strings.Contains(result.stdout+result.stderr, readTestToken) {
		t.Fatal("credentials in output")
	}
	return result
}

// Every request, including a failed resolution or offline command, must be
// read-only. Use an instance prefix to exercise URL joining and normalization.
func readServer(t *testing.T, custom http.HandlerFunc) http.RoundTripper {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+readTestToken || !strings.HasPrefix(r.URL.Path, "/demo/api/") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/demo/api")
		if r.URL.Path == "/users/me" {
			fmt.Fprint(w, `{"id":7,"username":"alice","timezone":"Europe/Paris"}`)
			return
		}
		custom(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv("KIMAI_URL", server.URL+"/demo/api/")
	t.Setenv("KIMAI_TOKEN", readTestToken)
	return server.Client().Transport
}

func readReply(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Errorf("write fixture: %v", err)
	}
}

func readEntry(id int, begin, end string, seconds int) map[string]any {
	return map[string]any{
		"id": id, "user": 7, "begin": begin, "end": end, "duration": seconds,
		"project":  map[string]any{"id": 42, "name": "Atlas", "start": nil, "end": nil, "customer": map[string]any{"id": 3, "name": "Acme"}},
		"activity": map[string]any{"id": 12, "name": "Dev"}, "tags": []string{"backend", "bugfix"}, "billable": true,
	}
}

func TestReadDiscoveryOffline(t *testing.T) {
	// Neither valid credentials nor an OS keyring should be needed here.
	t.Setenv("KIMAI_URL", "not-an-instance")
	t.Setenv("KIMAI_TOKEN", readTestToken)
	all := readData[[]specification](t, runReadCLI(t, nil, false, "commands", "--json"))
	seen := map[string]bool{}
	for _, s := range all {
		if seen[s.Command] || s.Command == "" || s.Usage == "" || s.Summary == "" || s.Flags == nil {
			t.Errorf("invalid or duplicate command %q", s.Command)
		}
		seen[s.Command] = true
	}
	for _, name := range []string{"status", "auth status", "config project", "list", "today", "week", "month", "report", "commands"} {
		if !seen["kimai "+name] {
			t.Errorf("missing %s", name)
		}
	}
	help := readData[specification](t, runReadCLI(t, nil, true, "report", "--help", "--agent"))
	if help.Command != "kimai report" || help.Examples == "" || help.Constraints == "" {
		t.Fatalf("incomplete agent help: %+v", help)
	}
	for _, flag := range []string{"tag", "group-by", "all-users", "csv", "json", "plain", "help"} {
		if !slices.ContainsFunc(help.Flags, func(f flagInfo) bool { return f.Name == flag }) {
			t.Errorf("missing --%s", flag)
		}
	}
	plain := runReadCLI(t, nil, true, "--version")
	if plain.exit != 0 || plain.stdout != "kimai test\n" {
		t.Errorf("version: %+v", plain)
	}
	runReadCLI(t, nil, false, "report", "--json", "--plain").envelope(t, "usage")
	runReadCLI(t, nil, false, "status", "--agent").envelope(t, "usage")
	runReadCLI(t, nil, false, "auth", "login").envelope(t, "authentication")
}

func TestReadStatusAndFormats(t *testing.T) {
	running := readEntry(142, "2026-12-07T22:30:00Z", "", 0)
	running["description"] = "Fix\x1b[2J\nlogin"
	other := readEntry(143, "2026-12-07T21:00:00Z", "", 0)
	other["user"] = 80
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/timesheets/active" {
			t.Errorf("unexpected endpoint: %s", r.URL)
		}
		readReply(t, w, []any{running, other, running})
	})
	identity := readData[struct {
		Source string
		User   struct{ Username string }
	}](t, runReadCLI(t, tr, false, "auth", "status"))
	if identity.Source != "environment" || identity.User.Username != "alice" {
		t.Errorf("identity %+v", identity)
	}
	for _, tty := range []bool{false, true} {
		args := []string{"status"}
		if tty {
			args = append(args, "--json")
		}
		data := readData[[]struct {
			ID      int
			Begin   string
			Elapsed int `json:"elapsed_seconds"`
		}](t, runReadCLI(t, tr, tty, args...))
		if len(data) != 1 || data[0].ID != 142 || data[0].Elapsed != 3600 || data[0].Begin != "2026-12-07T23:30:00+01:00" {
			t.Fatalf("status: %+v", data)
		}
		args = []string{"status"}
		if !tty {
			args = append(args, "--plain")
		}
		got := runReadCLI(t, tr, tty, args...)
		if got.exit != 0 || got.stderr != "" || !strings.Contains(got.stdout, "#142 · Atlas · Dev") || !strings.Contains(got.stdout, "1h00") || strings.Contains(got.stdout, "#143") || strings.Contains(got.stdout, "\x1b") {
			t.Fatalf("text status: %+v", got)
		}
	}
}

func TestReadEmptyAndMissingOwner(t *testing.T) {
	for _, test := range []struct{ body, code string }{
		{`[]`, ""}, {`[{"id":12,"begin":"2026-12-07T11:00:00Z"}]`, "invalid_response"},
	} {
		tr := readServer(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, test.body) })
		res := runReadCLI(t, tr, false, "status").envelope(t, test.code)
		if test.code == "" && string(res.Data) != "[]" {
			t.Fatalf("empty status should be []: %s", res.Data)
		}
	}
}

func TestReadListResolvesNamesFiltersAndPages(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/customers":
			fmt.Fprint(w, `[{"id":3,"name":"Acme"}]`)
		case "/projects":
			if q.Get("customer") != "3" || q.Get("ignoreDates") != "1" || q.Get("visible") != "3" {
				t.Errorf("customer not forwarded: %v", q)
			}
			fmt.Fprint(w, `[{"id":42,"name":"Atlas","customer":3}]`)
		case "/activities":
			if q.Get("project") != "42" {
				t.Errorf("project not forwarded: %v", q)
			}
			fmt.Fprint(w, `[{"id":12,"name":"Dev","project":42}]`)
		case "/timesheets":
			for key, want := range map[string]string{
				"begin": "2026-12-08T00:00:00", "end": "2026-12-08T23:59:59", "full": "1",
				"customer": "3", "project": "42", "activity": "12",
			} {
				if q.Get(key) != want {
					t.Errorf("%s: want %q, got %v", key, want, q)
				}
			}
			if !slices.Equal(q["tags[]"], []string{"backend", "bugfix"}) {
				t.Errorf("tags: %v", q)
			}
			w.Header().Set("X-Total-Pages", "2")
			w.Header().Set("X-Page", q.Get("page"))
			w.Header().Set("X-Total-Count", "6")
			entry := func(id int) map[string]any {
				return readEntry(id, "2026-12-07T23:00:00Z", "2026-12-07T23:30:00Z", 1800)
			}
			switch q.Get("page") {
			case "1":
				other := entry(1)
				other["user"] = 9
				different := entry(2)
				different["activity"] = 13
				wrongTag := entry(3)
				wrongTag["tags"] = []string{"support"}
				readReply(t, w, []any{other, different, wrongTag})
			case "2":
				outside := entry(4)
				outside["begin"] = "2026-12-07T22:59:59Z"
				readReply(t, w, []any{outside, entry(5), entry(5)})
			default:
				t.Errorf("unexpected page %v", q)
			}
		default:
			t.Errorf("unexpected endpoint %s", r.URL)
		}
	})
	data := readData[[]struct{ ID int }](t, runReadCLI(t, tr, false, "list", "--from", "2026-12-08", "--to", "2026-12-08",
		"--client", "Acme", "--project", "atlas", "--activity", "Dev", "--tag", "backend,bugfix"))
	if len(data) != 1 || data[0].ID != 5 {
		t.Fatalf("wrong filtered rows: %+v", data)
	}
}

func TestReadPeriodsAndReports(t *testing.T) {
	tue := readEntry(21, "2026-12-07T23:00:00Z", "2026-12-07T23:30:00Z", 1800)
	mon := readEntry(22, "2026-12-07T08:00:00Z", "2026-12-07T09:00:00Z", 3600)
	mon["billable"] = false
	sun := readEntry(23, "2026-12-06T22:00:00Z", "2026-12-07T00:00:00Z", 7200)
	active := readEntry(24, "2026-12-07T22:30:00Z", "", 0)
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/timesheets/active":
			readReply(t, w, []any{active})
		case "/timesheets":
			q := r.URL.Query()
			ranges := map[string]string{
				"2026-12-08T00:00:00": "2026-12-08T23:59:59",
				"2026-12-07T00:00:00": "2026-12-13T23:59:59",
				"2026-12-01T00:00:00": "2026-12-31T23:59:59",
			}
			if q.Get("active") != "0" || q.Get("end") == "" || ranges[q.Get("begin")] != q.Get("end") {
				t.Errorf("incorrect bounds: %v", q)
			}
			readReply(t, w, []any{tue, mon, sun, active})
		default:
			t.Errorf("unexpected endpoint: %s", r.URL)
		}
	})
	type item struct{ ID int }
	today := readData[struct {
		Entries, Active []item
		Seconds         int `json:"total_seconds"`
	}](t, runReadCLI(t, tr, false, "today"))
	if len(today.Entries) != 1 || today.Entries[0].ID != 21 || len(today.Active) != 1 || today.Active[0].ID != 24 || today.Seconds != 1800 {
		t.Fatalf("today: %+v", today)
	}
	type period struct {
		Report struct {
			Total struct {
				Seconds int `json:"duration_seconds"`
			}
		}
		Daily  []struct{ Dimensions map[string]string }
		Active []item
	}
	week := readData[period](t, runReadCLI(t, tr, false, "week"))
	if week.Report.Total.Seconds != 5400 || len(week.Active) != 1 || len(week.Daily) != 2 || week.Daily[0].Dimensions["day"] != "2026-12-07" {
		t.Fatalf("weekly report included overnight Sunday or running entry: %+v", week)
	}
	plain := runReadCLI(t, tr, false, "week", "--plain")
	for _, fragment := range []string{"2026-12-07 → 2026-12-13", "Lun", "Dim", "Atlas", "1h30", "hors total", "#24"} {
		if !strings.Contains(plain.stdout, fragment) {
			t.Errorf("week missing %q in %+v", fragment, plain)
		}
	}
	month := readData[period](t, runReadCLI(t, tr, false, "month"))
	if month.Report.Total.Seconds != 12600 || len(month.Active) != 1 {
		t.Errorf("month: %+v", month)
	}
	report := runReadCLI(t, tr, false, "report", "--period", "week", "--group-by", "client,project,tag", "--csv")
	records, err := csv.NewReader(strings.NewReader(report.stdout)).ReadAll()
	if err != nil || report.exit != 0 || report.stderr != "" || len(records) != 3 {
		t.Fatalf("report: %+v %v", report, err)
	}
	for _, row := range records[1:] {
		for key, want := range map[string]string{
			"client": "Acme", "project": "Atlas", "count": "2", "duration_seconds": "5400", "billable_seconds": "1800", "non_billable_seconds": "3600",
			"overlapping_tags": "true", "report_duration_seconds": "5400",
		} {
			idx := slices.Index(records[0], key)
			if idx < 0 || row[idx] != want {
				t.Errorf("%s: want %q in %v", key, want, records)
			}
		}
	}
	runReadCLI(t, tr, false, "list", "--period", "month", "--from", "2026-12-08").envelope(t, "usage")
	runReadCLI(t, tr, false, "report", "--group-by", "invalid").envelope(t, "usage")
}

func TestReadPageFailureRejectsIncompleteReport(t *testing.T) {
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/timesheets" {
			t.Errorf("unexpected %s", r.URL)
		}
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("X-Total-Pages", "2")
			readReply(t, w, []any{readEntry(21, "2026-12-07T23:00:00Z", "2026-12-07T23:30:00Z", 1800)})
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, `{"message":"cannot list %s"}`, readTestToken)
	})
	failure := runReadCLI(t, tr, false, "report").envelope(t, "api_error")
	if len(failure.Data) != 0 || !*failure.Retryable {
		t.Fatalf("partial data or non-retryable response on 503: %+v", failure)
	}
	file := runReadCLI(t, tr, false, "report", "--csv")
	if file.exit == 0 || file.stdout != "" || file.stderr == "" {
		t.Fatalf("partial CSV: %+v", file)
	}
}

func TestReadRepositoryConfigAndAmbiguity(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{".git", "app"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(dir, "app"))
	tr := readServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/projects":
			fmt.Fprint(w, `[{"id":42,"name":"Atlas","customer":3,"parentTitle":"Acme","globalActivities":false},{"id":83,"name":"Atlas","customer":9,"parentTitle":"Bravo"}]`)
		case "/activities":
			if r.URL.Query().Get("project") != "42" {
				t.Errorf("project missing: %s", r.URL)
			}
			fmt.Fprint(w, `[{"id":12,"name":"Dev","project":42},{"id":15,"name":"Dev","project":83},{"id":22,"name":"Dev","project":null}]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	result := runReadCLI(t, tr, false, "config", "project", "Atlas", "--activity", "Dev").envelope(t, "ambiguous")
	var options []struct {
		ID          int
		ParentTitle string
	}
	if err := json.Unmarshal(result.Data, &options); err != nil || len(options) != 2 || options[0].ID != 42 || options[1].ParentTitle != "Bravo" {
		t.Fatalf("ambiguous response: %s, %v", result.Data, err)
	}
	file := filepath.Join(dir, ".kimai", "config.json")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("ambiguous project wrote config: %v", err)
	}
	type settings struct {
		Defaults struct{ Project, Activity int }
		Source   string
	}
	saved := readData[settings](t, runReadCLI(t, tr, false, "config", "project", "#42", "--activity", "Dev"))
	if saved.Defaults.Project != 42 || saved.Defaults.Activity != 12 || !strings.HasSuffix(saved.Source, filepath.Join(".kimai", "config.json")) {
		t.Fatalf("incorrect defaults: %+v", saved)
	}
	raw, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(raw), readTestToken) || strings.Contains(string(raw), "https://") {
		t.Fatalf("invalid repository config: %v", err)
	}
	t.Setenv("KIMAI_TOKEN", "")
	shown := readData[settings](t, runReadCLI(t, tr, false, "config", "show"))
	if shown != saved {
		t.Errorf("config show %+v differs from config project %+v", shown, saved)
	}
	runReadCLI(t, tr, false, "auth", "status").envelope(t, "authentication")
}
