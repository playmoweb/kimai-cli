package kimai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/output"
	"github.com/playmoweb/kimai-cli/internal/tracking"
)

// ProjectRecord retains the difference between a field hidden by permissions and
// one the server explicitly returned as null, including after clearing a date.
type ProjectRecord map[string]json.RawMessage

func (p ProjectRecord) ID() int {
	var id int
	_ = json.Unmarshal(p["id"], &id)
	return id
}

// Values use ISO calendar dates and time budgets in seconds. Kimai's project
// form takes different date formats on POST and PATCH and parses durations as text.
func (c *Client) SaveProject(ctx context.Context, id int, fields map[string]any) (ProjectRecord, error) {
	method, path := "POST", "/projects"
	if id != 0 {
		method, path = "PATCH", fmt.Sprintf("/projects/%d", id)
	}
	body := maps.Clone(fields)
	for _, field := range []string{"start", "end", "orderDate", "lockedUntil"} {
		if date, ok := body[field].(string); ok && method == "PATCH" {
			body[field] = date + "T00:00:00"
		}
	}
	if seconds, ok := body["timeBudget"].(int64); ok {
		body["timeBudget"] = fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}

	var record ProjectRecord
	if _, err := c.request(ctx, method, path, nil, body, &record); err != nil {
		return nil, err
	}
	if record.ID() <= 0 || id != 0 && record.ID() != id {
		code := "write_unconfirmed"
		if method == "POST" {
			code = "creation_unconfirmed"
		}
		return nil, output.Fail(code, "Projet non confirmé dans la réponse de Kimai.", "Vérifiez le projet avec kimai projects --all avant toute nouvelle écriture.")
	}
	var mismatched []string
	for key, expected := range fields {
		// The standard project serializer omits invoiceText even on a
		// successful update. The CLI reports this field as unreadable.
		if key == "invoiceText" && record[key] == nil {
			continue
		}
		if !projectFieldMatches(key, record[key], expected) {
			mismatched = append(mismatched, key)
		}
	}
	if len(mismatched) > 0 {
		slices.Sort(mismatched)
		err := output.Fail("write_mismatch", "Valeurs non confirmées par Kimai pour "+strings.Join(mismatched, ", ")+".", fmt.Sprintf("Vérifiez le projet #%d avant toute nouvelle écriture.", record.ID()))
		err.Data = record
		return nil, err
	}
	return record, nil
}

func projectFieldMatches(key string, raw json.RawMessage, expected any) bool {
	if raw == nil {
		return false
	}
	if expected == nil {
		return bytes.Equal(raw, []byte("null"))
	}
	switch key {
	case "customer":
		var ref Ref
		return json.Unmarshal(raw, &ref) == nil && ref.ID == expected
	case "teams":
		var refs []Ref
		if err := json.Unmarshal(raw, &refs); err != nil {
			return false
		}
		for _, id := range expected.([]int) {
			if !slices.ContainsFunc(refs, func(ref Ref) bool { return ref.ID == id }) {
				return false
			}
		}
		return true
	case "timeBudget", "budget":
		var number json.Number
		if err := json.Unmarshal(raw, &number); err != nil {
			return false
		}
		amount, ok := new(big.Rat).SetString(number.String())
		want, valid := new(big.Rat).SetString(fmt.Sprint(expected))
		return ok && valid && amount.Cmp(want) == 0
	case "start", "end", "orderDate", "lockedUntil":
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return false
		}
		day, _, ok := tracking.ParseProjectDay(value)
		return ok && day != nil && *day == expected
	}
	switch value := expected.(type) {
	case bool:
		return string(raw) == strconv.FormatBool(value)
	case string:
		var actual string
		return json.Unmarshal(raw, &actual) == nil && actual == value
	}
	return false
}
