package kimai

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/playmoweb/kimai-cli/internal/output"
)

const fakeToken = "test-token-never-print"
const sampleEntry = `{"id":142,"user":7,"project":42,"activity":12,"begin":"2026-12-08T09:00:00+0100","end":"2026-12-08T10:30:00+0100","duration":5400}`

func simulated(t *testing.T, handle http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+fakeToken || r.Header.Get("Accept") != "application/json" {
			t.Error("missing Bearer or JSON headers")
		}
		if !strings.HasPrefix(r.URL.Path, "/work/api/") {
			t.Errorf("unexpected base URL on %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		handle(w, r)
	}))
	t.Cleanup(s.Close)
	return New(s.URL+"/work/", fakeToken, s.Client().Transport)
}

func assertFailure(t *testing.T, err error, code string, retry bool) {
	t.Helper()
	var result *output.Result
	if !errors.As(err, &result) || result.Code != code || result.OK || result.Exit == 0 || result.Retryable == nil || *result.Retryable != retry {
		t.Fatalf("want %s retryable=%t, got %#v", code, retry, err)
	}
	body, e := json.Marshal(result)
	if e != nil || strings.Contains(string(body), fakeToken) || strings.Contains(err.Error(), fakeToken) || strings.ContainsAny(err.Error(), "\n\r\x1b") {
		t.Error("error leaked credentials or raw control characters")
	}
}

func TestPersonalReadEndpoints(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("wrong method %s", r.Method)
		}
		switch r.URL.Path {
		case "/work/api/users/me":
			io.WriteString(w, `{"id":7,"username":"sam","timezone":"Europe/Paris"}`)
		case "/work/api/config/timesheet":
			io.WriteString(w, `{"defaultBeginTime":"09:00","trackingMode":"default","activeEntriesHardLimit":2}`)
		case "/work/api/timesheets/active":
			io.WriteString(w, "[]")
		case "/work/api/timesheets/142", "/work/api/timesheets/143":
			io.WriteString(w, sampleEntry)
		case "/work/api/activities":
			if r.URL.Query().Get("project") != "42" {
				t.Error("lost project filter")
			}
			io.WriteString(w, `[{"id":12,"name":"Dev","project":42},{"id":23,"name":"Review","project":null}]`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	ctx := t.Context()
	if u, err := c.Me(ctx); err != nil || u.ID != 7 || u.Timezone != "Europe/Paris" || u.Username != "sam" {
		t.Fatalf("identity: %+v %v", u, err)
	}
	if s, err := c.Settings(ctx); err != nil || s.DefaultBegin != "09:00" || s.Limit != 2 || s.Mode != "default" {
		t.Fatalf("settings: %+v %v", s, err)
	}
	if entries, err := c.Active(ctx); err != nil || entries == nil || len(entries) != 0 {
		t.Fatalf("active list: %+v %v", entries, err)
	}
	if entry, err := c.Entry(ctx, 142); err != nil || entry.Duration != 5400 {
		t.Fatalf("entry: %+v %v", entry, err)
	}
	_, err := c.Entry(ctx, 143)
	assertFailure(t, err, "invalid_response", false)
	opts, err := c.Options(ctx, "activities", url.Values{"project": {"42"}})
	if err != nil || len(opts) != 2 || opts[0].Project.ID != 42 || opts[1].Project.ID != 0 {
		t.Fatalf("options: %+v %v", opts, err)
	}
}

func TestListCombinesPagesWithoutDroppingFilters(t *testing.T) {
	var calls atomic.Int32
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		page := calls.Add(1)
		q := r.URL.Query()
		if page > 2 || r.Method != "GET" || r.URL.Path != "/work/api/timesheets" || q.Get("page") != fmt.Sprint(page) || q.Get("size") != "200" || q.Get("full") != "1" || q.Get("tags") != "backend & mobile" || q.Get("begin") != "2026-12-08T00:00:00" {
			t.Errorf("unexpected request %d %s", page, r.URL)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("X-Total-Pages", "2")
		w.Header().Set("X-Total-Count", "2")
		w.Header().Set("X-Page", fmt.Sprint(page))
		fmt.Fprintf(w, `[{"id":%d,"user":7,"begin":"2026-12-08T09:00:00+0100"}]`, page)
	})
	entries, err := c.List(t.Context(), url.Values{"tags": {"backend & mobile"}, "begin": {"2026-12-08T00:00:00"}})
	if err != nil || calls.Load() != 2 || len(entries) != 2 || entries[0].ID != 1 || entries[1].ID != 2 {
		t.Fatalf("pagination: %+v, %v", entries, err)
	}
}

func TestListRejectsIncompleteResults(t *testing.T) {
	for _, tc := range []struct {
		name, first, second, page, count, body, code string
		status                                       int
	}{
		{"invalid header", "bad", "", "", "", "", "pagination", 200},
		{"zero pages with data", "0", "", "", "", "", "pagination", 200},
		{"missing header", "2", "", "", "", "", "pagination", 200},
		{"changing count of pages", "2", "3", "", "", "", "pagination", 200},
		{"unexpected page", "2", "2", "1", "", "", "pagination", 200},
		{"wrong total count", "2", "2", "2", "3", "", "pagination", 200},
		{"empty middle page", "3", "3", "2", "", "[]", "pagination", 200},
		{"empty final page", "2", "2", "2", "", "[]", "pagination", 200},
		{"second page forbidden", "2", "2", "", "", "", "forbidden", 403},
		{"invalid second page JSON", "2", "2", "", "", "[", "invalid_response", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("page") == "1" {
					w.Header().Set("X-Total-Pages", tc.first)
				} else {
					w.Header().Set("X-Total-Pages", tc.second)
					w.Header().Set("X-Page", tc.page)
					w.Header().Set("X-Total-Count", tc.count)
					w.WriteHeader(tc.status)
					if tc.body != "" {
						io.WriteString(w, tc.body)
						return
					}
				}
				io.WriteString(w, "["+sampleEntry+"]")
			})
			items, err := c.List(t.Context(), nil)
			assertFailure(t, err, tc.code, false)
			if items != nil {
				t.Error("partial page escaped as a result")
			}
		})
	}
}

func TestListMissingHeadersAtPageSize(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "["+strings.Repeat(sampleEntry+",", 199)+sampleEntry+"]")
	})
	_, err := c.List(t.Context(), nil)
	assertFailure(t, err, "pagination", false)
}

func TestHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		retry  bool
	}{
		{400, "validation", false}, {401, "authentication", false}, {403, "forbidden", false},
		{404, "not_found", false}, {409, "conflict", false}, {422, "validation", false},
		{429, "rate_limited", true}, {503, "api_error", true},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"message":"refused\n\u001b[0m %s","debug":"%s"}`, fakeToken, fakeToken)
			})
			_, err := c.Me(t.Context())
			assertFailure(t, err, tc.code, tc.retry)
		})
	}
}

func TestNeverFollowRedirect(t *testing.T) {
	var received atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		w.WriteHeader(204)
	}))
	defer other.Close()
	for _, target := range []string{"/work/api/unexpected", other.URL + "/other"} {
		c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/work/api/users/me" {
				received.Add(1)
				w.WriteHeader(204)
				return
			}
			http.Redirect(w, r, target, 307)
		})
		_, err := c.Me(t.Context())
		if err == nil || strings.Contains(err.Error(), fakeToken) {
			t.Fatalf("redirect: %v", err)
		}
	}
	if received.Load() != 0 {
		t.Fatal("request was redirected")
	}
}

func TestInvalidResponseAndMissingIdentity(t *testing.T) {
	for _, body := range []string{"null", "[", `"text"`, "", `{"id":0}`} {
		c := simulated(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
		_, err := c.Me(t.Context())
		want := "invalid_response"
		if body == `{"id":0}` {
			want = "authentication"
		}
		assertFailure(t, err, want, false)
	}
}

type brokenTransport struct{ calls atomic.Int32 }

func (b *brokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	b.calls.Add(1)
	if r.Body != nil {
		r.Body.Close()
	}
	return nil, errors.New("connection dropped after send " + fakeToken)
}

func TestDroppedConnectionDistinguishesReadAndWrite(t *testing.T) {
	b := &brokenTransport{}
	c := New("https://example.invalid", fakeToken, b)
	_, err := c.Me(t.Context())
	assertFailure(t, err, "network", true)
	_, err = c.Create(t.Context(), map[string]any{"project": 42})
	assertFailure(t, err, "creation_unconfirmed", false)
	err = c.Delete(t.Context(), 142)
	assertFailure(t, err, "write_unconfirmed", false)
	if b.calls.Load() != 3 {
		t.Fatal("request replayed without confirmation")
	}
}

func TestAmbiguousCreationNeverRetried(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"timeout", 408, "{}"}, {"server failure", 500, "{}"}, {"invalid receipt", 201, "{"},
		{"missing receipt", 204, ""}, {"null response", 200, "null"}, {"missing ID", 201, `{"begin":"2026-12-08T10:00:00+0100"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			_, err := c.Create(t.Context(), map[string]any{"project": 42})
			assertFailure(t, err, "creation_unconfirmed", false)
			if calls.Load() != 1 {
				t.Fatal("client replayed POST")
			}
		})
	}
}

func TestListRemembersAdvertisedCount(t *testing.T) {
	for _, tc := range []struct {
		first, last string
		wantErr     bool
	}{
		{"2", "", false}, {"3", "", true}, {"3", "2", true}, {"1", "2", true},
		{"invalid", "2", true}, {"-1", "2", true},
	} {
		t.Run(tc.first+"-"+tc.last, func(t *testing.T) {
			c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
				page := r.URL.Query().Get("page")
				w.Header().Set("X-Total-Pages", "2")
				if page == "1" {
					w.Header().Set("X-Total-Count", tc.first)
				} else if tc.last != "" {
					w.Header().Set("X-Total-Count", tc.last)
				}
				fmt.Fprintf(w, `[{"id":%s,"begin":"2026-12-08T09:00:00+0100"}]`, page)
			})
			items, err := c.List(t.Context(), nil)
			if tc.wantErr {
				assertFailure(t, err, "pagination", false)
				if items != nil {
					t.Fatal("leaked partial list")
				}
			} else if err != nil || len(items) != 2 {
				t.Fatalf("valid list rejected: %v", err)
			}
		})
	}
}

func TestListZeroPages(t *testing.T) {
	for _, page := range []string{"", "0", "1", "2"} {
		t.Run("page="+page, func(t *testing.T) {
			c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Page", page)
				w.Header().Set("X-Total-Pages", "0")
				w.Header().Set("X-Total-Count", "0")
				io.WriteString(w, "[]")
			})
			items, err := c.List(t.Context(), nil)
			if page == "2" {
				assertFailure(t, err, "pagination", false)
				return
			}
			if err != nil || len(items) != 0 || items == nil {
				t.Fatalf("expected non-nil empty slice, got %#v %v", items, err)
			}
		})
	}
}

func TestWritesUseCorrectEndpointsAndPayload(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		switch r.Method + " " + r.URL.Path {
		case "POST /work/api/timesheets":
			if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil || body["begin"] != "2026-12-08T09:00:00" || body["end"] != "2026-12-08T10:30:00" || body["duration"] != nil {
				t.Errorf("unexpected create payload: %v", body)
			}
			w.WriteHeader(201)
		case "PATCH /work/api/timesheets/142":
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["description"] != "Dev" {
				t.Errorf("wrong patch payload: %v", body)
			}
		case "PATCH /work/api/timesheets/142/stop":
			if r.ContentLength != 0 {
				t.Error("unexpected stop payload")
			}
		case "DELETE /work/api/timesheets/142":
			w.WriteHeader(204)
			return
		default:
			t.Errorf("unexpected route: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, sampleEntry)
	})
	ctx := t.Context()
	if entry, err := c.Create(ctx, map[string]any{"begin": "2026-12-08T09:00:00", "end": "2026-12-08T10:30:00"}); err != nil || entry.ID != 142 || entry.End.IsZero() {
		t.Fatalf("create: %+v %v", entry, err)
	}
	if entry, err := c.Update(ctx, 142, map[string]any{"description": "Dev"}); err != nil || entry.ID != 142 {
		t.Fatalf("update: %+v %v", entry, err)
	}
	if entry, err := c.Stop(ctx, 142); err != nil || entry.End.IsZero() {
		t.Fatalf("stop: %+v %v", entry, err)
	}
	if err := c.Delete(ctx, 142); err != nil {
		t.Fatal(err)
	}
}

func TestWrongWriteReceipts(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"id":142,"begin":"2026-12-08T09:00:00+0100","end":null}`)
	})
	_, err := c.Update(t.Context(), 143, map[string]any{"description": "Dev"})
	assertFailure(t, err, "write_unconfirmed", false)
	_, err = c.Stop(t.Context(), 142)
	assertFailure(t, err, "write_unconfirmed", false)
}

func TestTruncatedResponses(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4000")
		io.WriteString(w, "{}")
	})
	_, err := c.Me(t.Context())
	assertFailure(t, err, "invalid_response", false)
	_, err = c.Create(t.Context(), map[string]any{})
	assertFailure(t, err, "creation_unconfirmed", false)
}

func TestFormErrorsAndDeletionReceipt(t *testing.T) {
	c := simulated(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			fmt.Fprint(w, "<html>Login required</html>")
			return
		}
		w.WriteHeader(400)
		fmt.Fprintf(w, `{"message":"Validation Failed","errors":{"errors":["Overlap"],"children":{"end":{"errors":["Bad end\\n %s"]},"debug":{"errors":["private"]}}}}`, fakeToken)
	})
	_, err := c.Create(t.Context(), map[string]any{})
	assertFailure(t, err, "validation", false)
	if !strings.Contains(err.Error(), "Overlap") || !strings.Contains(err.Error(), "Bad end") || strings.Contains(err.Error(), "private") {
		t.Fatalf("unexpected validation details: %s", err)
	}
	assertFailure(t, c.Delete(t.Context(), 142), "write_unconfirmed", false)
}
