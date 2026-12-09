// Package report aggregates completed Kimai entries. All renderers use the same
// totals, including when a single entry contributes to several tag groups.
package report

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/playmoweb/kimai-cli/internal/kimai"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

type Report struct {
	Groups              []string `json:"groups"`
	Rows                []Row    `json:"rows"`
	Total               Metrics  `json:"total"`
	OverlappingTags     bool     `json:"overlapping_tags"`
	ProjectDatesWarning string   `json:"project_dates_warning,omitempty"`
}

type Row struct {
	Dimensions map[string]string `json:"dimensions"`
	IDs        map[string]int    `json:"ids,omitempty"`
	Metrics
	*BudgetUsage
	*tracking.ProjectDates
}

// Only team rows grouped by project have a budget column. A nil percentage
// distinguishes unavailable or unset budgets from a real zero consumption.
type BudgetUsage struct {
	BudgetUsedPercent *float64 `json:"budget_used_percent"`
	BudgetPeriod      string   `json:"budget_period,omitempty"`
}

func (r Row) budgetPercent() *float64 {
	if r.BudgetUsage == nil {
		return nil
	}
	return r.BudgetUsedPercent
}

// Undefined averages, ratios and billable totals are null in JSON. Seconds
// from Kimai remain integers until a mean or a percentage is calculated.
type Metrics struct {
	Count              int      `json:"count"`
	DurationSeconds    int64    `json:"duration_seconds"`
	AverageSeconds     *float64 `json:"average_seconds"`
	SharePercent       *float64 `json:"share_percent"`
	BillableSeconds    *int64   `json:"billable_seconds"`
	NonBillableSeconds *int64   `json:"non_billable_seconds"`
	BillablePercent    *float64 `json:"billable_percent"`
}

type tally struct {
	count              int
	duration, billable int64
	unknown            bool
}

func (t *tally) add(e kimai.Entry) {
	t.count++
	t.duration += int64(e.Duration)
	if e.Billable == nil {
		t.unknown = true
	} else if *e.Billable {
		t.billable += int64(e.Duration)
	}
}

func (t tally) metrics(total int64) Metrics {
	m := Metrics{Count: t.count, DurationSeconds: t.duration}
	if t.count > 0 {
		avg := float64(t.duration) / float64(t.count)
		m.AverageSeconds = &avg
	}
	if total > 0 {
		share := 100 * float64(t.duration) / float64(total)
		m.SharePercent = &share
	}
	if !t.unknown {
		non := t.duration - t.billable
		m.BillableSeconds = &t.billable
		m.NonBillableSeconds = &non
		if t.duration > 0 {
			rate := 100 * float64(t.billable) / float64(t.duration)
			m.BillablePercent = &rate
		}
	}
	return m
}

var labels = map[string]string{
	"day": "Jour", "week": "Semaine", "month": "Mois", "user": "Utilisateur", "client": "Client",
	"project": "Projet", "activity": "Activité", "tag": "Tag", "billable": "Facturable",
}

// NormalizeGroups validates the user's ordered grouping criteria before fetching data.
func NormalizeGroups(groups []string) ([]string, error) {
	if len(groups) == 0 {
		return []string{"project"}, nil
	}
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		g = strings.TrimSpace(g)
		if g == "customer" {
			g = "client"
		}
		if _, ok := labels[g]; !ok {
			return nil, fmt.Errorf("regroupement inconnu %q (day, week, month, user, client, project, activity, tag, billable)", g)
		}
		if slices.Contains(out, g) {
			return nil, fmt.Errorf("regroupement répété %q", g)
		}
		out = append(out, g)
	}
	return out, nil
}

// Each slot is either an entity ID or a string. This avoids conflating
// identically named projects, or names containing a delimiter.
type key [9]struct {
	id    int
	value string
}

func refFor(g string, e kimai.Entry) kimai.Ref {
	switch g {
	case "user":
		return e.User
	case "client":
		return e.Customer
	case "project":
		return e.Project
	case "activity":
		return e.Activity
	}
	return kimai.Ref{}
}

func entryKey(groups []string, e kimai.Entry, loc *time.Location) key {
	var k key
	begin := e.Begin.In(loc)
	for i, g := range groups {
		switch g {
		case "day":
			k[i].value = begin.Format(time.DateOnly)
		case "week":
			y, w := begin.ISOWeek()
			k[i].value = fmt.Sprintf("%04d-W%02d", y, w)
		case "month":
			k[i].value = begin.Format("2006-01")
		case "billable":
			if e.Billable == nil {
				k[i].value = "unknown"
			} else {
				k[i].value = strconv.FormatBool(*e.Billable)
			}
		case "user", "client", "project", "activity":
			r := refFor(g, e)
			k[i].id = r.ID
			if r.ID == 0 {
				k[i].value = r.Name
			}
		}
	}
	return k
}

func newRow(k key, groups []string, e kimai.Entry) Row {
	r := Row{Dimensions: make(map[string]string, len(groups))}
	for i, g := range groups {
		r.Dimensions[g] = k[i].value
		if k[i].id != 0 {
			if r.IDs == nil {
				r.IDs = make(map[string]int)
			}
			r.IDs[g] = k[i].id
			r.Dimensions[g] = refFor(g, e).Name
		}
	}
	return r
}

// completed visits each saved ID once, even if page boundaries moved during a fetch.
func completed(entries []kimai.Entry, visit func(kimai.Entry)) {
	seen := make(map[int]bool, len(entries))
	for _, e := range entries {
		if e.End.IsZero() || seen[e.ID] {
			continue
		}
		if e.ID != 0 {
			seen[e.ID] = true
		}
		visit(e)
	}
}

// Build assigns the entire server-reported duration to the local start date.
func Build(entries []kimai.Entry, groups []string, loc *time.Location) (Report, error) {
	groups, err := NormalizeGroups(groups)
	if err != nil {
		return Report{}, err
	}
	if loc == nil {
		return Report{}, fmt.Errorf("fuseau horaire manquant")
	}
	r := Report{Groups: groups, Rows: []Row{}}
	tag := slices.Index(groups, "tag")
	type bucket struct {
		row  Row
		sums tally
	}
	buckets := map[key]*bucket{}
	var total tally
	add := func(k key, e kimai.Entry) {
		b := buckets[k]
		if b == nil {
			b = &bucket{row: newRow(k, groups, e)}
			buckets[k] = b
		}
		b.sums.add(e)
	}
	completed(entries, func(e kimai.Entry) {
		total.add(e)
		k := entryKey(groups, e, loc)
		if tag < 0 {
			add(k, e)
			return
		}
		seen := map[string]bool{}
		for _, name := range e.Tags {
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			k[tag].value = name
			add(k, e)
		}
		if len(seen) == 0 {
			add(k, e)
		}
		if len(seen) > 1 {
			r.OverlappingTags = true
		}
	})
	r.Total = total.metrics(total.duration)
	for _, b := range buckets {
		b.row.Metrics = b.sums.metrics(total.duration)
		r.Rows = append(r.Rows, b.row)
	}
	slices.SortFunc(r.Rows, func(a, b Row) int {
		for _, g := range groups {
			if c := cmp.Compare(a.Dimensions[g], b.Dimensions[g]); c != 0 {
				return c
			}
			if c := cmp.Compare(a.IDs[g], b.IDs[g]); c != 0 {
				return c
			}
		}
		return 0
	})
	return r, nil
}
