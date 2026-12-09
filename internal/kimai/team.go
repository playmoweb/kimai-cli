package kimai

import (
	"context"
	"math"
	"net/url"

	"github.com/playmoweb/kimai-cli/internal/output"
)

type teamEntry Entry

func (e *teamEntry) UnmarshalJSON(b []byte) error {
	return (*Entry)(e).decode(b, true)
}

// TeamEntries uses the same paginated collection for stopped and running
// entries. /timesheets/active is restricted to the authenticated user.
func (c *Client) TeamEntries(ctx context.Context, q url.Values) ([]Entry, error) {
	if q == nil {
		q = url.Values{}
	}
	q.Set("user", "all")
	q.Set("full", "1")
	q.Set("orderBy", "id")
	q.Set("order", "ASC")
	items, err := pages[teamEntry](ctx, c, "/timesheets", q)
	if err != nil {
		if output.AsError(err).Code == "forbidden" {
			return nil, output.Fail("forbidden", "Kimai a refusé la consultation des temps de l’équipe.", "Vérifiez le droit view_other_timesheet et l’accès aux projets dans Kimai.")
		}
		return nil, err
	}
	entries := make([]Entry, 0, len(items))
	seen := make(map[int]bool, len(items))
	var total int64
	for _, e := range items {
		if e.User.ID <= 0 || e.Project.ID <= 0 {
			return nil, output.Fail("invalid_response", "Utilisateur ou projet manquant sur une saisie.", "Vérifiez les droits de lecture des saisies.")
		}
		if seen[e.ID] {
			return nil, output.Fail("pagination", "Une saisie apparaît plusieurs fois dans les résultats.", "Relancez le rapport.")
		}
		seen[e.ID] = true
		if !e.End.IsZero() {
			if int64(e.Duration) > math.MaxInt64-total {
				return nil, output.Fail("invalid_response", "Durée cumulée invalide.", "Vérifiez les durées dans Kimai.")
			}
			total += int64(e.Duration)
		}
		e.Description = ""
		entries = append(entries, Entry(e))
	}
	return entries, nil
}
