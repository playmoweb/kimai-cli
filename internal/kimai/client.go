package kimai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/playmoweb/kimai-cli/internal/output"
)

// Client is scoped to one invocation. Its HTTP transport never follows a redirect
// with the account token, including redirects to a different path on the same host.
type Client struct {
	base, token string
	http        *http.Client
}

func New(base, token string, transport http.RoundTripper) *Client {
	return &Client{base: strings.TrimRight(base, "/") + "/api", token: token, http: &http.Client{
		Timeout: 20 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func projectRequest(path string) bool {
	return path == "/projects" || strings.HasPrefix(path, "/projects/") || strings.HasPrefix(path, "/teams/")
}

func uncertain(method, path string) error {
	if projectRequest(path) {
		hint := "Relisez le projet dans Kimai avant toute nouvelle écriture."
		switch {
		case strings.HasPrefix(path, "/teams/"):
			return output.Fail("write_unconfirmed", "Modification de l’équipe non confirmée.", "Vérifiez les projets associés à l’équipe dans Kimai avant de réessayer.")
		case strings.Contains(path, "/comments"):
			hint = "Consultez kimai project comment list pour vérifier l’état du commentaire avant de réessayer."
		case strings.Contains(path, "/rates"):
			hint = "Consultez kimai project rate list pour vérifier les tarifs du projet avant de réessayer."
		case strings.HasSuffix(path, "/meta"):
			hint = "Vérifiez la valeur du champ personnalisé dans Kimai avant de réessayer."
		case path == "/projects":
			hint = "Cherchez le projet avec kimai projects --all avant toute nouvelle création."
		}
		if method == http.MethodPost {
			return output.Fail("creation_unconfirmed", "Création non confirmée par Kimai.", hint)
		}
		return output.Fail("write_unconfirmed", "Modification non confirmée par Kimai.", hint)
	}
	if method == http.MethodPost {
		return output.Fail("creation_unconfirmed", "Création non confirmée par Kimai.", "Vérifiez les saisies avec kimai list et kimai status avant toute nouvelle tentative.")
	}
	return output.Fail("write_unconfirmed", "Modification non confirmée par Kimai.", "Vérifiez l’état de la saisie avant de réessayer.")
}

func (c *Client) request(ctx context.Context, method, path string, q url.Values, payload, dst any) (http.Header, error) {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, output.Fail("configuration", "Adresse Kimai invalide.", "Vérifiez l’URL de l’instance.")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "kimai-cli")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	write := method != http.MethodGet
	if err != nil {
		if write {
			return nil, uncertain(method, path)
		}
		e := output.Fail("network", "Connexion à Kimai impossible.", "Vérifiez le réseau, le certificat HTTPS et l’URL de l’instance.")
		*e.Retryable = true
		return nil, e
	}
	defer res.Body.Close()
	const maxBody = 32 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(b) > maxBody {
		if write {
			return nil, uncertain(method, path)
		}
		return nil, output.Fail("invalid_response", "Réponse Kimai incomplète ou trop volumineuse.", "Réduisez la période demandée.")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		if write && (res.StatusCode >= 500 || res.StatusCode == 408) {
			return nil, uncertain(method, path)
		}
		return nil, c.httpError(res.StatusCode, path, b)
	}
	if method == http.MethodDelete {
		expected := http.StatusNoContent
		if dst != nil {
			// Removing a project from a team returns the updated team.
			expected = http.StatusOK
		}
		if res.StatusCode != expected {
			return nil, uncertain(method, path)
		}
	}
	if dst != nil {
		if bytes.Equal(bytes.TrimSpace(b), []byte("null")) || json.Unmarshal(b, dst) != nil {
			if write {
				return nil, uncertain(method, path)
			}
			return nil, output.Fail("invalid_response", "Réponse Kimai invalide pour "+path+".", "Vérifiez la version et le contrat de /api/doc.")
		}
	}
	return res.Header, nil
}

func (c *Client) httpError(status int, path string, b []byte) error {
	code, hint := "api_error", "Vérifiez les paramètres dans /api/doc."
	switch status {
	case 401:
		code, hint = "authentication", "Vérifiez le jeton avec kimai auth status."
	case 403:
		code, hint = "forbidden", "Vérifiez les droits et les périodes verrouillées dans Kimai."
	case 404:
		code, hint = "not_found", "Vérifiez la ressource et l’adresse de l’instance."
	case 409:
		code, hint = "conflict", "Relisez la ressource concernée avant de réessayer."
	case 400, 422:
		code, hint = "validation", "Vérifiez le projet, l’activité, les horaires et les chevauchements."
		if projectRequest(path) {
			hint = "Vérifiez les champs signalés et les options prises en charge par votre instance dans /api/doc."
		}
	case 429:
		code, hint = "rate_limited", "Attendez avant de relancer la requête."
	}
	type fieldErrors struct {
		Errors []string `json:"errors"`
	}
	var v struct {
		Message string `json:"message"`
		Errors  struct {
			fieldErrors
			Children map[string]fieldErrors `json:"children"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(b, &v)
	msg := fmt.Sprintf("Kimai HTTP %d", status)
	detail := func(s string) {
		if s != "" && len(s) < 500 && len(msg) < 1000 {
			msg += " — " + output.Clean(strings.ReplaceAll(s, c.token, "[masqué]"))
		}
	}
	detail(v.Message)
	if code == "validation" {
		for _, s := range v.Errors.Errors {
			detail(s)
		}
		fields := []string{"begin", "end", "project", "activity", "description", "tags", "billable"}
		if projectRequest(path) {
			fields = append(fields, "name", "customer", "start", "orderDate", "lockedUntil", "number", "orderNumber", "invoiceText", "color", "visible", "globalActivities", "timeBudget", "budget", "budgetType", "teams", "rate", "internalRate", "isFixed", "user", "comment", "message", "pinned", "value")
		}
		for _, field := range fields {
			for _, s := range v.Errors.Children[field].Errors {
				detail(field + " : " + s)
			}
		}
	}
	e := output.Fail(code, msg, hint)
	*e.Retryable = status == 429 || status >= 500 || status == 408
	return e
}

func (c *Client) Me(ctx context.Context) (User, error) {
	var u User
	_, err := c.request(ctx, "GET", "/users/me", nil, nil, &u)
	if err == nil && u.ID <= 0 {
		err = output.Fail("authentication", "Identité Kimai absente.", "Vérifiez le compte connecté.")
	}
	return u, err
}

func (c *Client) Settings(ctx context.Context) (Settings, error) {
	var s Settings
	_, err := c.request(ctx, "GET", "/config/timesheet", nil, nil, &s)
	return s, err
}

// Do not return incomplete results if the page count changes during a read.
func pages[T any](ctx context.Context, c *Client, path string, q url.Values) ([]T, error) {
	const pageSize = 200
	if q == nil {
		q = url.Values{}
	}
	all := []T{}
	totalPages, totalItems := -1, -1
	for page := 1; ; page++ {
		q.Set("page", strconv.Itoa(page))
		q.Set("size", strconv.Itoa(pageSize))
		var items []T
		h, err := c.request(ctx, "GET", path, q, nil, &items)
		if err != nil {
			return nil, err
		}
		// Older Kimai versions return all projects even with page and size.
		// Only an exact page without counts is ambiguous. Request the full
		// collection explicitly in that case, keeping the original filters.
		if path == "/projects" && page == 1 && len(items) == pageSize && h.Get("X-Total-Pages") == "" && h.Get("X-Total-Count") == "" {
			q.Del("page")
			q.Del("size")
			items = nil
			h, err = c.request(ctx, "GET", path, q, nil, &items)
			if err != nil {
				return nil, err
			}
			if len(items) < pageSize {
				return nil, output.Fail("pagination", "Nombre de projets incohérent.", "Relancez la consultation.")
			}
		}
		last := 1
		if raw := h.Get("X-Total-Pages"); raw != "" {
			last, err = strconv.Atoi(raw)
			if err != nil || last < 0 || (last == 0 && len(items) > 0) || (page > 1 && last != totalPages) {
				return nil, output.Fail("pagination", "Pagination incohérente.", "Relancez la consultation.")
			}
		} else if page > 1 || (len(items) >= pageSize && path == "/timesheets") {
			return nil, output.Fail("pagination", "En-tête X-Total-Pages manquant.", "Vérifiez que le proxy transmet les en-têtes Kimai.")
		}
		if len(items) == 0 && (page > 1 || last > 1) {
			return nil, output.Fail("pagination", "Page de résultats vide inattendue.", "Relancez la consultation.")
		}
		if raw := h.Get("X-Page"); raw != "" && raw != strconv.Itoa(page) && !(last == 0 && raw == "0") {
			return nil, output.Fail("pagination", "Numéro de page inattendu.", "Vérifiez le serveur Kimai.")
		}
		if raw := h.Get("X-Total-Count"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || (totalItems != -1 && totalItems != n) {
				return nil, output.Fail("pagination", "Nombre de résultats incohérent.", "Relancez la consultation.")
			}
			totalItems = n
		}
		totalPages = last
		all = append(all, items...)
		if totalItems >= 0 && page < last && len(all) >= totalItems {
			return nil, output.Fail("pagination", "Nombre de pages incohérent.", "Relancez la consultation.")
		}
		if page >= last {
			if totalItems >= 0 && len(all) != totalItems {
				return nil, output.Fail("pagination", "Nombre de résultats incomplet.", "Relancez la consultation.")
			}
			return all, nil
		}
	}
}

func (c *Client) Options(ctx context.Context, resource string, q url.Values) ([]Option, error) {
	return pages[Option](ctx, c, "/"+resource, q)
}

// Project can be read even when the account cannot see the time budget.
func (c *Client) Project(ctx context.Context, id int) (Option, error) {
	project, err := c.readProject(ctx, id)
	return project.Option, err
}

func (c *Client) readProject(ctx context.Context, id int) (ProjectBudget, error) {
	var project ProjectBudget
	if _, err := c.request(ctx, "GET", fmt.Sprintf("/projects/%d", id), nil, nil, &project); err != nil {
		return ProjectBudget{}, err
	}
	if project.ID != id || project.ID <= 0 {
		return ProjectBudget{}, output.Fail("invalid_response", "Kimai a renvoyé un autre projet.", "Vérifiez l’identifiant du projet.")
	}
	if project.Customer.Name == "" {
		project.Customer.Name = project.ParentTitle
	}
	return project, nil
}

func (c *Client) List(ctx context.Context, q url.Values) ([]Entry, error) {
	if q == nil {
		q = url.Values{}
	}
	q.Set("full", "1")
	return pages[Entry](ctx, c, "/timesheets", q)
}
func (c *Client) Active(ctx context.Context) ([]Entry, error) {
	var a []Entry
	_, err := c.request(ctx, "GET", "/timesheets/active", nil, nil, &a)
	return a, err
}

func (c *Client) Entry(ctx context.Context, id int) (Entry, error) {
	var e Entry
	_, err := c.request(ctx, "GET", fmt.Sprintf("/timesheets/%d", id), nil, nil, &e)
	if err == nil && e.ID != id {
		err = output.Fail("invalid_response", "La saisie retournée ne correspond pas à l’identifiant demandé.", "")
	}
	return e, err
}

// ResolveLabels expands numeric relations for a terminal confirmation.
// Historical entries may reference archived resources. Keep their IDs on error.
func (c *Client) ResolveLabels(ctx context.Context, e *Entry) {
	for _, relation := range []struct {
		resource string
		ref      *Ref
	}{{"projects", &e.Project}, {"activities", &e.Activity}} {
		if relation.ref.Name != "" || relation.ref.ID <= 0 {
			continue
		}
		var ref Ref
		path := fmt.Sprintf("/%s/%d", relation.resource, relation.ref.ID)
		if _, err := c.request(ctx, "GET", path, nil, nil, &ref); err == nil && ref.ID == relation.ref.ID {
			relation.ref.Name = ref.Name
		}
	}
}

func (c *Client) Create(ctx context.Context, fields map[string]any) (Entry, error) {
	var e Entry
	_, err := c.request(ctx, "POST", "/timesheets", url.Values{"full": {"true"}}, fields, &e)
	return e, err
}
func (c *Client) Update(ctx context.Context, id int, fields map[string]any) (Entry, error) {
	var e Entry
	_, err := c.request(ctx, "PATCH", fmt.Sprintf("/timesheets/%d", id), nil, fields, &e)
	if err == nil && e.ID != id {
		err = uncertain("PATCH", "/timesheets")
	}
	return e, err
}
func (c *Client) Stop(ctx context.Context, id int) (Entry, error) {
	var e Entry
	_, err := c.request(ctx, "PATCH", fmt.Sprintf("/timesheets/%d/stop", id), nil, nil, &e)
	if err == nil && (e.ID != id || e.End.IsZero()) {
		err = uncertain("PATCH", "/timesheets")
	}
	return e, err
}
func (c *Client) Delete(ctx context.Context, id int) error {
	_, err := c.request(ctx, "DELETE", fmt.Sprintf("/timesheets/%d", id), nil, nil, nil)
	return err
}
