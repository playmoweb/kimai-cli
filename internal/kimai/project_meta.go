package kimai

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"

	"github.com/playmoweb/kimai-cli/internal/output"
)

type ProjectMetaField struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value"`
}

// Use the JSON type returned by Kimai. Text identifiers such as "001"
// must keep their leading zeroes, while numeric fields can normalize 1.00 to 1.
func (f ProjectMetaField) Matches(requested string) bool {
	raw := string(f.Value)
	switch raw {
	case "null":
		return requested == ""
	case "true", "false":
		if requested == "" {
			return raw == "false"
		}
		want, err := strconv.ParseBool(strings.TrimSpace(requested))
		return err == nil && want == (raw == "true")
	}
	if strings.HasPrefix(raw, `"`) {
		var actual string
		return json.Unmarshal(f.Value, &actual) == nil && actual == requested
	}
	actual, ok := new(big.Rat).SetString(raw)
	want, valid := new(big.Rat).SetString(strings.TrimSpace(requested))
	return ok && valid && actual.Cmp(want) == 0
}

type projectMetaResponse struct {
	ID     int                `json:"id"`
	Fields []ProjectMetaField `json:"metaFields"`
}

func (c *Client) ProjectMetaFields(ctx context.Context, id int) ([]ProjectMetaField, error) {
	var project projectMetaResponse
	if _, err := c.request(ctx, http.MethodGet, fmt.Sprintf("/projects/%d", id), nil, nil, &project); err != nil {
		return nil, err
	}
	if project.ID != id || project.Fields == nil {
		return nil, output.Fail("invalid_response", "Impossible de lire les champs personnalisés du projet.", "Vérifiez la fiche du projet dans Kimai.")
	}
	return project.Fields, nil
}

func (c *Client) SetProjectMetaField(ctx context.Context, id int, name, value string) ([]ProjectMetaField, error) {
	var project projectMetaResponse
	path := fmt.Sprintf("/projects/%d/meta", id)
	if _, err := c.request(ctx, http.MethodPatch, path, nil, map[string]string{"name": name, "value": value}, &project); err != nil {
		return nil, err
	}
	if project.ID != id {
		return nil, output.Fail("write_unconfirmed", "Kimai n’a pas confirmé le projet modifié.", fmt.Sprintf("Relisez les champs avec kimai project meta list %d.", id))
	}
	// Kimai accepts writes to configured non-visible fields but only serializes
	// visible fields in the project it returns.
	return project.Fields, nil
}
