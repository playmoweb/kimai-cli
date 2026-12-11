package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/playmoweb/kimai-cli/internal/kimai"
)

func TestProjectMetaSetVerifiesReturnedValue(t *testing.T) {
	for _, tc := range []struct {
		name, requested, returned, code string
	}{
		{"different text", "new", `"old"`, "write_mismatch"},
		{"text identifier keeps leading zeroes", "001", `"1"`, "write_mismatch"},
		{"normalized number", "8.00", "8", ""},
		{"different large integers", "9007199254740993", "9007199254740992", "write_mismatch"},
		{"normalized bool", "0", "false", ""},
		{"different bool", "false", "true", "write_mismatch"},
		{"cleared value", "", "null", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patches := 0
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == "/projects/42" {
					fmt.Fprint(w, `{"id":42,"name":"Atlas"}`)
					return
				}
				expectWrite(t, r, "PATCH", "/projects/42/meta", fmt.Sprintf(`{"name":"reference","value":%q}`, tc.requested))
				patches++
				fmt.Fprintf(w, `{"id":42,"metaFields":[{"name":"reference","value":%s}]}`, tc.returned)
			})
			result := runReadCLI(t, tr, false, "project", "meta", "set", "42", "--name", "reference", "--value", tc.requested)
			env := result.envelope(t, tc.code)
			var data struct {
				Name          string
				Value         json.RawMessage
				ValueReturned bool `json:"value_returned"`
			}
			if err := json.Unmarshal(env.Data, &data); err != nil {
				t.Fatal(err)
			}
			if patches != 1 || data.Name != "reference" || !data.ValueReturned || string(data.Value) != tc.returned {
				t.Fatalf("sent %d updates, result data %s", patches, env.Data)
			}
		})
	}
}

func TestProjectMetaSetAndList(t *testing.T) {
	value := "original"
	project := func() map[string]any {
		return map[string]any{"id": 42, "name": "Atlas", "metaFields": []map[string]string{{"name": "reference", "value": value}}}
	}
	tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /projects/42":
			readReply(t, w, project())
		case "PATCH /projects/42/meta":
			expectWrite(t, r, "PATCH", "/projects/42/meta", `{"name":"reference","value":""}`)
			value = ""
			readReply(t, w, project())
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	run := func(args ...string) readOutput {
		return runReadCLI(t, tr, false, append([]string{"project", "meta"}, args...)...)
	}
	run("set", "42", "--name", "reference").envelope(t, "usage")
	got := readData[map[string]any](t, run("set", "42", "--name", "reference", "--value", ""))
	if got["project"] != float64(42) || got["name"] != "reference" || got["value"] != "" || got["value_returned"] != true {
		t.Fatalf("unexpected result %+v", got)
	}
	fields := readData[[]kimai.ProjectMetaField](t, run("list", "42"))
	if len(fields) != 1 || string(fields[0].Value) != `""` {
		t.Fatalf("expected updated field, got %+v", fields)
	}
}

func TestProjectMetaChecksProjectAndVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, response, code string
		status               int
	}{
		{"hidden field", `{"id":42,"metaFields":[]}`, "", 200},
		{"missing field", `{"message":"Unknown meta-field requested"}`, "not_found", 404},
		{"unexpected project", `{"id":43}`, "write_unconfirmed", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patches := 0
			tr := writeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == "/projects/42" {
					fmt.Fprint(w, `{"id":42,"name":"Atlas"}`)
					return
				}
				expectWrite(t, r, "PATCH", "/projects/42/meta", `{"name":"reference","value":"A-24"}`)
				patches++
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			})
			result := runReadCLI(t, tr, false, "project", "meta", "set", "42", "--name", "reference", "--value", "A-24")
			if tc.code != "" {
				result.envelope(t, tc.code)
			} else {
				data := readData[map[string]any](t, result)
				if data["value_returned"] != false || data["name"] != "reference" {
					t.Errorf("expected non-visible value: %+v", data)
				}
				if _, reported := data["value"]; reported {
					t.Errorf("reported a value not returned by Kimai: %+v", data)
				}
			}
			if patches != 1 {
				t.Fatalf("sent %d metadata updates", patches)
			}
		})
	}
}
