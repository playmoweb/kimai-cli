package kimai

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEntryNumericAndExpandedRelations(t *testing.T) {
	var e Entry
	if err := json.Unmarshal([]byte(sampleEntry), &e); err != nil {
		t.Fatal(err)
	}
	if e.ID != 142 || e.Project.ID != 42 || e.Project.String() != "#42" || e.Activity.ID != 12 || e.User.ID != 7 || e.Duration != 5400 || e.Tags == nil || e.Billable != nil {
		t.Fatalf("numeric relations: %+v", e)
	}
	if e.Begin.UTC().Format(time.RFC3339) != "2026-12-08T08:00:00Z" || e.End.Sub(e.Begin) != 90*time.Minute {
		t.Fatalf("incorrect offset: %v to %v", e.Begin, e.End)
	}
	const expanded = `{
	  "id":143,"user":{"id":7,"username":"sam"},
	  "project":{"id":44,"name":"Atlas","customer":{"id":33,"name":"Acme"}},
	  "activity":{"id":12,"name":"Dev"},"billable":false,"tags":["api","test"],
	  "begin":"2026-12-08T09:00:00+01:00","end":null,"duration":null
	}`
	if err := json.Unmarshal([]byte(expanded), &e); err != nil {
		t.Fatal(err)
	}
	if e.Project.ID != 44 || e.Project.String() != "Atlas" || e.Customer.ID != 33 || e.Customer.String() != "Acme" || e.User.ID != 7 || e.Activity.String() != "Dev" || e.Billable == nil || *e.Billable || len(e.Tags) != 2 || !e.End.IsZero() || e.Duration != 0 {
		t.Fatalf("expanded relations: %+v", e)
	}
}

func TestEntryLocalize(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 10, 32, 0, 0, loc)
	var e Entry
	if err := json.Unmarshal([]byte(`{"id":1,"begin":"2026-12-08T08:00:00Z","end":null}`), &e); err != nil {
		t.Fatal(err)
	}
	e.Localize(now)
	if e.Elapsed == nil || *e.Elapsed != 5520 || e.Begin.Hour() != 9 || e.Begin.Location() != loc || !e.End.IsZero() {
		t.Fatalf("active: %+v", e)
	}
	e.Localize(now.Add(-2 * time.Hour))
	if e.Elapsed == nil || *e.Elapsed != 0 {
		t.Error("a future start must not make elapsed negative")
	}
	if err := json.Unmarshal([]byte(sampleEntry), &e); err != nil {
		t.Fatal(err)
	}
	e.Localize(now)
	if e.Elapsed != nil || e.Begin.Location() != loc || e.End.Location() != loc || e.Duration != 5400 {
		t.Fatalf("stopped: %+v", e)
	}
}

func TestEntryRejectsUnknownDateAndRelationShapes(t *testing.T) {
	for _, bad := range []string{
		`{}`, `{"id":142}`, `{"id":0,"begin":"2026-12-08T08:00:00Z"}`,
		`{"id":142,"begin":"2026-12-08T09:00:00"}`,
		`{"id":142,"begin":"2026-12-08T08:00:00Z","end":"not a date"}`,
		`{"id":142,"begin":"2026-12-08T08:00:00Z","project":"Atlas"}`,
		`{"id":142,"begin":"2026-12-08T08:00:00Z","project":{"id":42,"customer":"Acme"}}`,
	} {
		var e Entry
		if err := json.Unmarshal([]byte(bad), &e); err == nil {
			t.Errorf("accepted malformed entry %s", bad)
		}
	}
}
