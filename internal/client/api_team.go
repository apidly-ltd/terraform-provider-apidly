package client

import (
	"context"
	"net/http"
	"net/url"
)

// Webhooks, secrets, variable sets, scheduled actions, alerts and the budget. Every call here is an operation of the
// public OpenAPI snapshot; none is added for the provider.

// ---- Webhooks ----

// Webhook is a webhook endpoint. Secret is set only in the answer that creates it.
type Webhook struct {
	ID                  string   `json:"id"`
	URL                 string   `json:"url"`
	Format              string   `json:"format"`
	Events              []string `json:"events"`
	Description         string   `json:"description"`
	Active              bool     `json:"active"`
	DisabledReason      *string  `json:"disabledReason"`
	SecretHint          string   `json:"secretHint"`
	ConsecutiveFailures int64    `json:"consecutiveFailures"`
	CreatedAt           string   `json:"createdAt"`
	Secret              string   `json:"secret"`
}

// ListWebhooks lists the organization's webhook endpoints. The API has no read of one endpoint, so the provider
// reads the list (needs the full scope).
func (c *Client) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	var out struct {
		Webhooks []Webhook `json:"webhooks"`
	}
	if err := c.Get(ctx, "/webhooks", nil, &out); err != nil {
		return nil, err
	}
	return out.Webhooks, nil
}

// CreateWebhook creates an endpoint; the answer carries the signing secret, shown only once. POST /webhooks has no
// Idempotency-Key, so the call is resent only after a 429.
func (c *Client) CreateWebhook(ctx context.Context, body map[string]any) (*Webhook, error) {
	var out struct {
		Webhook Webhook `json:"webhook"`
		Secret  string  `json:"secret"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/webhooks", Body: body, RetryOnlyRateLimited: true}, &out); err != nil {
		return nil, err
	}
	if out.Webhook.Secret == "" {
		out.Webhook.Secret = out.Secret
	}
	return &out.Webhook, nil
}

// UpdateWebhook changes any of url, format, description, events and active.
func (c *Client) UpdateWebhook(ctx context.Context, id string, body map[string]any) (*Webhook, error) {
	var out struct {
		Webhook Webhook `json:"webhook"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPatch, Path: "/webhooks/" + PathEscape(id), Body: body}, &out); err != nil {
		return nil, err
	}
	return &out.Webhook, nil
}

// DeleteWebhook deletes an endpoint.
func (c *Client) DeleteWebhook(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/webhooks/" + PathEscape(id)}, nil)
	return err
}

// ---- Secrets ----

// Secret is an organization secret (names and last four characters only; the value is never returned).
type Secret struct {
	Name      string `json:"name"`
	Last4     string `json:"last4"`
	UpdatedAt string `json:"updatedAt"`
}

// ListSecrets lists the secret names of the organization.
func (c *Client) ListSecrets(ctx context.Context) ([]Secret, error) {
	var out struct {
		Secrets []Secret `json:"secrets"`
	}
	if err := c.Get(ctx, "/secrets", nil, &out); err != nil {
		return nil, err
	}
	return out.Secrets, nil
}

// PutSecret creates a secret or replaces its value. PUT is idempotent, so it is retried like a GET.
func (c *Client) PutSecret(ctx context.Context, name, value string) (created bool, err error) {
	var out struct {
		Created bool `json:"created"`
	}
	_, err = c.Do(ctx, Request{Method: http.MethodPut, Path: "/secrets", Body: map[string]string{"name": name, "value": value}}, &out)
	return out.Created, err
}

// DeleteSecret deletes a secret by name.
func (c *Client) DeleteSecret(ctx context.Context, name string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/secrets", Query: url.Values{"name": {name}}}, nil)
	return err
}

// ---- Variable sets ----

// VariableSet is a saved set of environment variables (names only; values are never returned).
type VariableSet struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	VariableNames []string `json:"variableNames"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
}

// GetVariableSet reads one set by id.
func (c *Client) GetVariableSet(ctx context.Context, id string) (*VariableSet, error) {
	var out struct {
		VariableSet VariableSet `json:"variableSet"`
	}
	if err := c.Get(ctx, "/variable-sets/"+PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out.VariableSet, nil
}

// CreateVariableSet saves a set. POST /variable-sets has no Idempotency-Key, so it is resent only after a 429.
func (c *Client) CreateVariableSet(ctx context.Context, name string, variables map[string]string) (*VariableSet, error) {
	var out struct {
		VariableSet VariableSet `json:"variableSet"`
	}
	body := map[string]any{"name": name, "variables": variables}
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/variable-sets", Body: body, RetryOnlyRateLimited: true}, &out); err != nil {
		return nil, err
	}
	return &out.VariableSet, nil
}

// UpdateVariableSet renames a set and/or merges variables (a nil value removes a variable).
func (c *Client) UpdateVariableSet(ctx context.Context, id string, body map[string]any) (*VariableSet, error) {
	var out struct {
		VariableSet VariableSet `json:"variableSet"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPatch, Path: "/variable-sets/" + PathEscape(id), Body: body}, &out); err != nil {
		return nil, err
	}
	return &out.VariableSet, nil
}

// DeleteVariableSet deletes a set.
func (c *Client) DeleteVariableSet(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/variable-sets/" + PathEscape(id)}, nil)
	return err
}

// ---- Scheduled actions ----

// ScheduledAction is one action scheduled for a set time.
type ScheduledAction struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Status string `json:"status"`
	RunAt  string `json:"runAt"`

	TimeZone *string `json:"timeZone"`
	Server   *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"server"`
	Deployment *struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	} `json:"deployment"`
	Label              *string `json:"label"`
	ResultCode         *string `json:"resultCode"`
	ResultDeploymentID *string `json:"resultDeploymentId"`
	CreatedAt          string  `json:"createdAt"`
	FinishedAt         *string `json:"finishedAt"`
}

// ListScheduledActions lists pending actions first, then the latest finished ones. The API has no read of one action.
func (c *Client) ListScheduledActions(ctx context.Context, q url.Values) ([]ScheduledAction, error) {
	var out struct {
		ScheduledActions []ScheduledAction `json:"scheduledActions"`
	}
	if err := c.Get(ctx, "/scheduled-actions", q, &out); err != nil {
		return nil, err
	}
	return out.ScheduledActions, nil
}

// CreateScheduledAction schedules an action; the Idempotency-Key makes a retry safe.
func (c *Client) CreateScheduledAction(ctx context.Context, body map[string]any, idemKey string) (*ScheduledAction, error) {
	var out struct {
		ScheduledAction ScheduledAction `json:"scheduledAction"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/scheduled-actions", Body: body, IdempotencyKey: idemKey}, &out); err != nil {
		return nil, err
	}
	return &out.ScheduledAction, nil
}

// CancelScheduledAction cancels a pending action (409 not_cancellable once it ran, failed or was cancelled).
// Cancelling twice is a 409, so the call is not resent after a dropped connection.
func (c *Client) CancelScheduledAction(ctx context.Context, id string) (*ScheduledAction, error) {
	var out struct {
		ScheduledAction ScheduledAction `json:"scheduledAction"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/scheduled-actions/" + PathEscape(id) + "/cancel", RetryOnlyRateLimited: true}, &out); err != nil {
		return nil, err
	}
	return &out.ScheduledAction, nil
}

// ---- Alerts ----

// Alert is a usage alert.
type Alert struct {
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	ServerID         *string `json:"serverId"`
	Scope            string  `json:"scope"`
	ThresholdPercent *int64  `json:"thresholdPercent"`
	Minutes          *int64  `json:"minutes"`
	AmountMicros     *string `json:"amountMicros"`
	AmountUsd        *string `json:"amountUsd"`
	Enabled          bool    `json:"enabled"`
	State            string  `json:"state"`
	CreatedAt        string  `json:"createdAt"`
}

// GetAlert reads one alert.
func (c *Client) GetAlert(ctx context.Context, id string) (*Alert, error) {
	var out struct {
		Alert Alert `json:"alert"`
	}
	if err := c.Get(ctx, "/alerts/"+PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out.Alert, nil
}

// CreateAlert creates an alert. POST /alerts has no Idempotency-Key, so it is resent only after a 429.
func (c *Client) CreateAlert(ctx context.Context, body map[string]any) (*Alert, error) {
	var out struct {
		Alert Alert `json:"alert"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/alerts", Body: body, RetryOnlyRateLimited: true}, &out); err != nil {
		return nil, err
	}
	return &out.Alert, nil
}

// UpdateAlert changes the level or switches the alert on or off.
func (c *Client) UpdateAlert(ctx context.Context, id string, body map[string]any) (*Alert, error) {
	var out struct {
		Alert Alert `json:"alert"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPatch, Path: "/alerts/" + PathEscape(id), Body: body}, &out); err != nil {
		return nil, err
	}
	return &out.Alert, nil
}

// DeleteAlert deletes an alert.
func (c *Client) DeleteAlert(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/alerts/" + PathEscape(id)}, nil)
	return err
}

// ---- Budget ----

// Budget is the organization's monthly budget settings (the spend figures of the answer are not kept).
type Budget struct {
	MonthlyBudgetMicros       *string `json:"monthlyBudgetMicros"`
	AlertThresholds           []int64 `json:"alertThresholds"`
	HardStop                  bool    `json:"hardStop"`
	LowBalanceThresholdMicros *string `json:"lowBalanceThresholdMicros"`
}

// GetBudget reads the budget.
func (c *Client) GetBudget(ctx context.Context) (*Budget, error) {
	var out Budget
	if err := c.Get(ctx, "/budget", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PutBudget changes the budget: a key present is changed, a nil value clears the amount.
func (c *Client) PutBudget(ctx context.Context, body map[string]any) (*Budget, error) {
	var out Budget
	if _, err := c.Do(ctx, Request{Method: http.MethodPut, Path: "/budget", Body: body}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
