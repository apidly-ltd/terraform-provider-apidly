package fakeapi

import (
	"fmt"
	"net/http"
	"strings"
)

type apiKeyRec struct {
	ID, Name, Scope string
	LimitMicros     *int64
}

func micros2(p *int64) (any, any) {
	if p == nil {
		return nil, nil
	}
	return fmt.Sprintf("%d", *p), fmt.Sprintf("%d.%06d", *p/1_000_000, *p%1_000_000)
}

func (k *apiKeyRec) out() map[string]any {
	lm, lu := micros2(k.LimitMicros)
	return map[string]any{"id": k.ID, "name": k.Name, "prefix": "apd_" + k.ID[len(k.ID)-4:], "scope": k.Scope, "allowedCidrs": []string{},
		"permissions": nil, "endpointId": nil, "expiresAt": nil, "monthlyLimitMicros": lm, "monthlyLimitUsd": lu,
		"monthToDateMicros": "0", "monthToDateUsd": "0.000000", "createdAt": now()}
}

func limitFrom(w http.ResponseWriter, body map[string]any, key string) (*int64, bool) {
	v, ok := body[key]
	if !ok || v == nil {
		return nil, true
	}
	n, isInt := intField(v)
	if !isInt || n <= 0 || n > 100_000_000 {
		writeBodyErr(w, key, "Must be a positive whole number of cents.")
		return nil, false
	}
	m := n * 10_000
	return &m, true
}

func (f *Fake) apiKeysRoute(w http.ResponseWriter, m string, seg []string, body map[string]any) {
	t := f.team()
	scopeOK := func(s string) bool { return s == "read" || s == "servers" || s == "full" }
	switch {
	case len(seg) == 1 && m == http.MethodGet:
		items := []any{}
		for _, id := range t.apiKeySeq {
			if k, ok := t.apiKeys[id]; ok {
				items = append(items, k.out())
			}
		}
		writeJSON(w, 200, map[string]any{"keys": items})
	case len(seg) == 1 && m == http.MethodPost:
		name, _ := body["name"].(string)
		scope, hasScope := body["scope"].(string)
		if !hasScope {
			scope = "full"
		}
		if name == "" || len(name) > 60 {
			writeBodyErr(w, "name", "1 to 60 characters.")
			return
		}
		if !scopeOK(scope) {
			writeBodyErr(w, "scope", "Scope is read, servers or full.")
			return
		}
		lim, ok := limitFrom(w, body, "monthlyLimitCents")
		if !ok {
			return
		}
		k := &apiKeyRec{ID: f.nextID("key"), Name: name, Scope: scope, LimitMicros: lim}
		t.apiKeys[k.ID] = k
		t.apiKeySeq = append(t.apiKeySeq, k.ID)
		o := k.out()
		o["key"] = "apd_live_fake" + k.ID
		writeJSON(w, 201, map[string]any{"key": o})
	case len(seg) == 2 && m == http.MethodPatch:
		k, ok := t.apiKeys[seg[1]]
		if !ok {
			writeErr(w, 404, "not_found", "API key not found.")
			return
		}
		if n, has := body["name"].(string); has {
			if n == "" || len(n) > 60 {
				writeBodyErr(w, "name", "1 to 60 characters.")
				return
			}
			k.Name = n
		}
		if s, has := body["scope"].(string); has {
			if !scopeOK(s) {
				writeBodyErr(w, "scope", "Scope is read, servers or full.")
				return
			}
			k.Scope = s
		}
		writeJSON(w, 200, map[string]any{"key": k.out()})
	case len(seg) == 3 && seg[2] == "spending-limit" && m == http.MethodPut:
		k, ok := t.apiKeys[seg[1]]
		if !ok {
			writeErr(w, 404, "not_found", "API key not found.")
			return
		}
		if _, has := body["monthlyLimitCents"]; !has {
			writeBodyErr(w, "monthlyLimitCents", "Required.")
			return
		}
		lim, ok := limitFrom(w, body, "monthlyLimitCents")
		if !ok {
			return
		}
		k.LimitMicros = lim
		lm, lu := micros2(k.LimitMicros)
		writeJSON(w, 200, map[string]any{"key": map[string]any{"id": k.ID, "monthlyLimitMicros": lm, "monthlyLimitUsd": lu,
			"monthToDateMicros": "0", "monthToDateUsd": "0.000000"}})
	case len(seg) == 2 && m == http.MethodDelete:
		if _, ok := t.apiKeys[seg[1]]; !ok {
			writeErr(w, 404, "not_found", "API key not found.")
			return
		}
		delete(t.apiKeys, seg[1])
		writeJSON(w, 200, map[string]any{"revoked": true, "id": seg[1]})
	default:
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
	}
}

// RevokeAPIKey removes a key behind the provider's back (as if revoked in the console).
func (f *Fake) RevokeAPIKey(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.team().apiKeys, id)
}

// SetAPIKeyLimitCents changes a key's limit behind the provider's back (0 removes it).
func (f *Fake) SetAPIKeyLimitCents(id string, cents int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if k, ok := f.team().apiKeys[id]; ok {
		if cents == 0 {
			k.LimitMicros = nil
			return
		}
		m := cents * 10_000
		k.LimitMicros = &m
	}
}

// SetSpent sets this month's spend in micros for the budget status (tests only).
func (f *Fake) SetSpent(micros int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.team().spent = micros
}
