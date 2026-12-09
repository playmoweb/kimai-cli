package report

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
)

func entry(id, project int, name string, hours int, billable bool) kimai.Entry {
	begin := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	return kimai.Entry{
		ID: id, Project: kimai.Ref{ID: project, Name: name}, Customer: kimai.Ref{ID: 2, Name: "Acme"}, Activity: kimai.Ref{ID: 9, Name: "Développement"},
		Begin: begin, End: begin.Add(time.Duration(hours) * time.Hour), Duration: hours * 3600, Billable: &billable,
	}
}

func csvRecords(t *testing.T, r Report) []map[string]string {
	t.Helper()
	var out strings.Builder
	if err := r.CSV(&out); err != nil {
		t.Fatal(err)
	}
	data, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil || len(data) == 0 {
		t.Fatalf("invalid CSV %q, err=%v", out.String(), err)
	}
	rows := make([]map[string]string, 0, len(data)-1)
	for _, rec := range data[1:] {
		fields := map[string]string{}
		for j, cell := range rec {
			fields[data[0][j]] = cell
		}
		rows = append(rows, fields)
	}
	return rows
}

func TestParityAcrossFormats(t *testing.T) {
	entries := []kimai.Entry{
		entry(1, 10, "Atlas", 42, true), entry(2, 10, "Atlas", 6, false),
		entry(3, 20, "Apollo", 24, true), entry(4, 30, "Interne", 8, false),
	}
	active := entry(5, 20, "Apollo", 50, true)
	active.End = time.Time{}
	entries = append(entries, entries[0], active)
	r, err := Build(entries, nil, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Groups, []string{"project"}) || len(r.Rows) != 3 || r.Total.Count != 4 {
		t.Fatalf("report: %+v", r)
	}
	atlas := r.Rows[1]
	if atlas.IDs["project"] != 10 || atlas.Count != 2 || *atlas.AverageSeconds != 24*3600 || *atlas.SharePercent != 60 || *atlas.BillablePercent != 87.5 {
		t.Fatalf("Atlas: %+v", atlas)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var parsed Report
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	tot := parsed.Total
	if tot.DurationSeconds != 80*3600 || *tot.BillableSeconds != 66*3600 || *tot.NonBillableSeconds != 14*3600 || *tot.BillablePercent != 82.5 || *tot.SharePercent != 100 {
		t.Fatal(string(raw))
	}
	text := r.Text()
	for _, want := range []string{"80h00", "66h00", "14h00", "82,5 %", "87,5 %", "60 %"} {
		if !strings.Contains(text, want) {
			t.Errorf("want %q in %s", want, text)
		}
	}
	var total, billable int64
	for _, row := range csvRecords(t, r) {
		seconds, err := strconv.ParseInt(row["duration_seconds"], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		billed, err := strconv.ParseInt(row["billable_seconds"], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		total += seconds
		billable += billed
	}
	if total != tot.DurationSeconds || billable != *tot.BillableSeconds || float64(billable)*100/float64(total) != *tot.BillablePercent {
		t.Fatalf("CSV mismatch %d, %d", total, billable)
	}
}

func TestAllGroupsAndMidnight(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	e := entry(1, 42, "Atlas", 2, true)
	e.User = kimai.Ref{ID: 7, Name: "Alice"}
	e.Begin = time.Date(2021, 1, 3, 22, 0, 0, 0, time.UTC) // Sunday 23:00 in Paris
	e.End = e.Begin.Add(2 * time.Hour)
	e.Tags = []string{"bugfix", "backend", "bugfix", ""}
	r, err := Build([]kimai.Entry{e, e}, []string{"day", "week", "month", "user", "client", "project", "activity", "tag", "billable"}, loc)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OverlappingTags || len(r.Rows) != 2 || r.Total.Count != 1 || r.Total.DurationSeconds != 7200 {
		t.Fatalf("%+v", r)
	}
	for i, row := range r.Rows {
		expected := map[string]string{"day": "2021-01-03", "week": "2020-W53", "month": "2021-01", "user": "Alice", "client": "Acme", "project": "Atlas", "activity": "Développement", "billable": "true", "tag": []string{"backend", "bugfix"}[i]}
		for key, want := range expected {
			if row.Dimensions[key] != want {
				t.Errorf("%s=%q want %q", key, row.Dimensions[key], want)
			}
		}
		if row.Count != 1 || row.DurationSeconds != 7200 {
			t.Errorf("tag duplicate: %+v", row)
		}
	}
	if !strings.Contains(r.Text(), "se recoupent") {
		t.Fatal(r.Text())
	}
	rows := csvRecords(t, r)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	for _, row := range rows {
		if row["project_id"] != "42" || row["duration_seconds"] != "7200" || row["report_duration_seconds"] != "7200" || row["report_billable_percent"] != "100" || row["overlapping_tags"] != "true" {
			t.Fatal(row)
		}
	}
	monday := time.Date(2020, 12, 28, 0, 0, 0, 0, loc)
	got := Week([]kimai.Entry{e, e}, monday, nil)
	if !strings.Contains(strings.Join(strings.Fields(got), " "), "Total — — — — — — 2h00 2h00") {
		t.Fatal(got)
	}
	if got := Week([]kimai.Entry{e}, monday.AddDate(0, 0, 7), nil); strings.Contains(got, "Atlas") {
		t.Fatal(got)
	}
}

func TestMissingAndZero(t *testing.T) {
	r, err := Build(nil, nil, time.UTC)
	if err != nil || r.Rows == nil || len(r.Rows) != 0 || r.Total.AverageSeconds != nil || r.Total.BillablePercent != nil || r.Total.SharePercent != nil || len(csvRecords(t, r)) != 0 {
		t.Fatalf("empty: %+v %v", r, err)
	}
	e := entry(3, 4, "X", 1, false)
	r, err = Build([]kimai.Entry{e}, []string{"tag"}, time.UTC)
	if err != nil || *r.Total.BillablePercent != 0 || r.OverlappingTags || !strings.Contains(r.Text(), "Sans tag") {
		t.Fatalf("%v %s", err, r.Text())
	}
	e.Billable = nil
	r, err = Build([]kimai.Entry{e}, []string{"billable"}, time.UTC)
	if err != nil || r.Total.BillablePercent != nil || r.Total.BillableSeconds != nil || r.Total.NonBillableSeconds != nil || r.Rows[0].Dimensions["billable"] != "unknown" {
		t.Fatalf("%+v %v", r, err)
	}
	if csvRecords(t, r)[0]["billable_percent"] != "" {
		t.Fatal("missing billability became zero")
	}
	e.Duration = 0
	r, err = Build([]kimai.Entry{e}, nil, time.UTC)
	if err != nil || r.Total.Count != 1 || *r.Total.AverageSeconds != 0 || r.Total.SharePercent != nil || r.Total.BillablePercent != nil {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestHomonymsAndLocalDay(t *testing.T) {
	a, b := entry(1, 1, "Même nom", 1, true), entry(2, 2, "Même nom", 1, true)
	a.Begin = time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC)
	b.Begin = a.Begin
	r, err := Build([]kimai.Entry{b, a}, []string{"day", "project"}, time.FixedZone("UTC+1", 3600))
	if err != nil || len(r.Rows) != 2 || r.Rows[0].IDs["project"] != 1 || r.Rows[1].IDs["project"] != 2 || r.Rows[0].Dimensions["day"] != "2026-12-08" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestUserGroupsByID(t *testing.T) {
	a, b, c := entry(1, 42, "Atlas", 1, true), entry(2, 42, "Atlas", 2, false), entry(3, 42, "Atlas", 3, true)
	a.User = kimai.Ref{ID: 7, Name: "@Alex"}
	b.User = kimai.Ref{ID: 8, Name: "@Alex"}
	c.User = kimai.Ref{ID: 9}
	r, err := Build([]kimai.Entry{b, a, c}, []string{"user", "client", "project"}, time.UTC)
	if err != nil || len(r.Rows) != 3 {
		t.Fatalf("report: %+v %v", r, err)
	}
	for i, id := range []int{9, 7, 8} {
		if r.Rows[i].IDs["user"] != id {
			t.Fatalf("unexpected user order: %+v", r.Rows)
		}
	}
	text := r.Text()
	for _, want := range []string{"Utilisateur", "@Alex (#7)", "@Alex (#8)", "#9"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	rows := csvRecords(t, r)
	if len(rows) != 3 || rows[0]["user_id"] != "9" || rows[0]["user"] != "" || rows[1]["user"] != "'@Alex" || rows[2]["user_id"] != "8" || rows[2]["non_billable_seconds"] != "7200" {
		t.Fatalf("CSV: %+v", rows)
	}
}

func TestInputChecks(t *testing.T) {
	for _, bad := range [][]string{{""}, {"client", "customer"}, {"day", "day"}, {"project", "anything"}} {
		if _, err := Build(nil, bad, time.UTC); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := Build(nil, nil, nil); err == nil {
		t.Error("accepted a missing timezone")
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestCSVEscapingAndErrors(t *testing.T) {
	for _, s := range []string{"=2+2", " \t@sum", "-3+2", "＋x", "\r@sum", "\ufeff+1"} {
		if csvSafe(s) != "'"+s {
			t.Errorf("escaped %q as %q", s, csvSafe(s))
		}
	}
	e := entry(1, 1, "Démo, \"citation\"\nEt suite", 1, true)
	e.Tags = []string{"=2+2"}
	r, err := Build([]kimai.Entry{e}, []string{"project", "tag"}, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	fields := csvRecords(t, r)[0]
	if fields["project"] != e.Project.Name || fields["tag"] != "'=2+2" {
		t.Fatal(fields)
	}
	if err := r.CSV(brokenWriter{}); err == nil {
		t.Fatal("ignored CSV error")
	}
}
