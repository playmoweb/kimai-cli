package kimai

import (
	"context"
	"fmt"
	"net/http"

	"github.com/playmoweb/kimai-cli/internal/output"
)

type ProjectRate struct {
	ID           int      `json:"id"`
	Rate         *float64 `json:"rate"`
	InternalRate *float64 `json:"internalRate"`
	Fixed        *bool    `json:"isFixed"`
	User         *Ref     `json:"user"`
}

func (r ProjectRate) valid() bool {
	return r.ID > 0 && r.Rate != nil && *r.Rate >= 0 && r.Fixed != nil && (r.User == nil || r.User.ID > 0)
}

type NewProjectRate struct {
	Rate         float64  `json:"rate"`
	InternalRate *float64 `json:"internalRate,omitempty"`
	Fixed        bool     `json:"isFixed"`
	UserID       int      `json:"user,omitempty"`
}

func (c *Client) ProjectRates(ctx context.Context, project int) ([]ProjectRate, error) {
	var rates []ProjectRate
	path := fmt.Sprintf("/projects/%d/rates", project)
	if _, err := c.request(ctx, http.MethodGet, path, nil, nil, &rates); err != nil {
		return nil, err
	}
	for _, rate := range rates {
		if !rate.valid() {
			return nil, output.Fail("invalid_response", "Kimai a renvoyé un tarif incomplet.", "Vérifiez les tarifs dans Kimai.")
		}
	}
	return rates, nil
}

func (c *Client) AddProjectRate(ctx context.Context, project int, input NewProjectRate) (ProjectRate, error) {
	var rate ProjectRate
	path := fmt.Sprintf("/projects/%d/rates", project)
	if _, err := c.request(ctx, http.MethodPost, path, nil, input, &rate); err != nil {
		return rate, err
	}
	hint := fmt.Sprintf("Relisez les tarifs avec kimai project rate list %d.", project)
	if !rate.valid() {
		return rate, output.Fail("creation_unconfirmed", "Kimai a renvoyé un tarif incomplet après la création.", hint)
	}
	userID := 0
	if rate.User != nil {
		userID = rate.User.ID
	}
	if *rate.Rate != input.Rate || *rate.Fixed != input.Fixed || userID != input.UserID ||
		(input.InternalRate != nil && (rate.InternalRate == nil || *rate.InternalRate != *input.InternalRate)) {
		err := output.Fail("write_mismatch", "Le tarif renvoyé par Kimai diffère du tarif demandé.", hint)
		err.Data = rate
		return rate, err
	}
	return rate, nil
}

func (c *Client) RemoveProjectRate(ctx context.Context, project, rate int) error {
	path := fmt.Sprintf("/projects/%d/rates/%d", project, rate)
	_, err := c.request(ctx, http.MethodDelete, path, nil, nil, nil)
	return err
}
