package client

import (
	"context"
	"net/http"
)

// ---- API keys and the budget status ----

// APIKey is an API key of the organization as listed (never the secret).
type APIKey struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	Prefix             string  `json:"prefix"`
	Scope              string  `json:"scope"`
	MonthlyLimitMicros *string `json:"monthlyLimitMicros"`
	MonthToDateMicros  string  `json:"monthToDateMicros"`
}

// CreatedAPIKey is a new key: the secret comes with this answer only.
type CreatedAPIKey struct {
	APIKey
	Key string `json:"key"`
}

// BudgetStatus is this month's spend against the budget.
type BudgetStatus struct {
	Month        string  `json:"month"`
	Level        string  `json:"level"`
	Percent      float64 `json:"percent"`
	HardStop     bool    `json:"hardStop"`
	SpentMicros  string  `json:"spentMicros"`
	BudgetMicros *string `json:"budgetMicros"`
}

// ListAPIKeys lists the active keys.
func (c *Client) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	return ListAll[APIKey](ctx, c, "/api-keys", nil, "keys", 0)
}

// CreateAPIKey creates a key. limitCents nil: no monthly limit.
func (c *Client) CreateAPIKey(ctx context.Context, name, scope string, limitCents *int64) (*CreatedAPIKey, error) {
	var out struct {
		Key CreatedAPIKey `json:"key"`
	}
	body := map[string]any{"name": name, "scope": scope}
	if limitCents != nil {
		body["monthlyLimitCents"] = *limitCents
	}
	// Resent only after a 429: a resend after a 5xx could create a second key whose secret is lost.
	_, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/api-keys", RetryOnlyRateLimited: true, Body: body}, &out)
	if err != nil {
		return nil, err
	}
	return &out.Key, nil
}

// EditAPIKey changes the name and/or scope of a key (a nil value is left alone).
func (c *Client) EditAPIKey(ctx context.Context, id string, name, scope *string) error {
	body := map[string]any{}
	if name != nil {
		body["name"] = *name
	}
	if scope != nil {
		body["scope"] = *scope
	}
	_, err := c.Do(ctx, Request{Method: http.MethodPatch, Path: "/api-keys/" + PathEscape(id), Body: body}, nil)
	return err
}

// SetAPIKeyLimit sets the monthly limit in cents; nil removes it.
func (c *Client) SetAPIKeyLimit(ctx context.Context, id string, cents *int64) error {
	var v any
	if cents != nil {
		v = *cents
	}
	_, err := c.Do(ctx, Request{Method: http.MethodPut, Path: "/api-keys/" + PathEscape(id) + "/spending-limit",
		Body: map[string]any{"monthlyLimitCents": v}}, nil)
	return err
}

// RevokeAPIKey revokes a key.
func (c *Client) RevokeAPIKey(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/api-keys/" + PathEscape(id)}, nil)
	return err
}

// GetBudgetStatus reads this month's spend against the budget.
func (c *Client) GetBudgetStatus(ctx context.Context) (*BudgetStatus, error) {
	var out struct {
		Status BudgetStatus `json:"status"`
	}
	if err := c.Get(ctx, "/budget/status", nil, &out); err != nil {
		return nil, err
	}
	return &out.Status, nil
}
