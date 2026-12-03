package client

import (
	"context"
	"net/http"
	"net/url"
)

// Container registry logins (`/registries`). Every call here is an operation of the public OpenAPI snapshot.

// Registry is a saved container registry login. The token is write-only: only its last four characters come back.
type Registry struct {
	ID        string `json:"id"`
	Host      string `json:"host"`
	Username  string `json:"username"`
	Last4     string `json:"last4"`
	CreatedAt string `json:"createdAt"`
}

// FindRegistry reads the registry list page by page and returns the login with this id, or nil when there is none
// (the API has no read of one login).
func (c *Client) FindRegistry(ctx context.Context, id string) (*Registry, error) {
	cursor := ""
	for {
		q := url.Values{}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var out struct {
			Registries []Registry `json:"registries"`
			NextCursor *string    `json:"nextCursor"`
		}
		if err := c.Get(ctx, "/registries", q, &out); err != nil {
			return nil, err
		}
		for i := range out.Registries {
			if out.Registries[i].ID == id {
				return &out.Registries[i], nil
			}
		}
		if out.NextCursor == nil || *out.NextCursor == "" {
			return nil, nil
		}
		cursor = *out.NextCursor
	}
}

// CreateRegistry saves a login. POST /registries has no Idempotency-Key, so it is resent only after a 429.
func (c *Client) CreateRegistry(ctx context.Context, host, username, token string) (*Registry, error) {
	var out struct {
		Registry Registry `json:"registry"`
	}
	body := map[string]any{"host": host, "username": username, "token": token}
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/registries", Body: body, RetryOnlyRateLimited: true}, &out); err != nil {
		return nil, err
	}
	return &out.Registry, nil
}

// UpdateRegistry changes the username and/or the token of a login (the host never changes).
func (c *Client) UpdateRegistry(ctx context.Context, id string, body map[string]any) (*Registry, error) {
	var out struct {
		Registry Registry `json:"registry"`
	}
	if _, err := c.Do(ctx, Request{Method: http.MethodPatch, Path: "/registries/" + PathEscape(id), Body: body}, &out); err != nil {
		return nil, err
	}
	return &out.Registry, nil
}

// DeleteRegistry deletes a login.
func (c *Client) DeleteRegistry(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/registries/" + PathEscape(id)}, nil)
	return err
}
