package fakeapi

import (
	"net/http"
	"strings"
)

type registryRec struct {
	ID, Host, Username, Token string
}

func (g *registryRec) out() map[string]any {
	last4 := g.Token
	if len(last4) > 4 {
		last4 = last4[len(last4)-4:]
	}
	return map[string]any{"id": g.ID, "host": g.Host, "username": g.Username, "last4": last4, "createdAt": now()}
}

// registriesRoute serves /registries: list (one page), save, change username/token, delete.
func (f *Fake) registriesRoute(w http.ResponseWriter, m string, seg []string, body map[string]any) {
	if f.registries == nil {
		f.registries = map[string]*registryRec{}
	}
	str := func(k string) (string, bool) { s, ok := body[k].(string); return s, ok && s != "" }
	switch {
	case len(seg) == 1 && m == http.MethodGet:
		items := []any{}
		for _, id := range f.registrySeq {
			if g, ok := f.registries[id]; ok {
				items = append(items, g.out())
			}
		}
		writeJSON(w, 200, map[string]any{"registries": items, "nextCursor": nil})
	case len(seg) == 1 && m == http.MethodPost:
		host, h := str("host")
		user, u := str("username")
		tok, t := str("token")
		for k, ok := range map[string]bool{"host": h, "username": u, "token": t} {
			if !ok {
				writeBodyErr(w, k, "Required.")
				return
			}
		}
		g := &registryRec{ID: f.nextID("reg"), Host: host, Username: user, Token: tok}
		f.registries[g.ID] = g
		f.registrySeq = append(f.registrySeq, g.ID)
		writeJSON(w, 201, map[string]any{"registry": g.out()})
	case len(seg) == 2 && (m == http.MethodPatch || m == http.MethodDelete):
		g, ok := f.registries[seg[1]]
		if !ok {
			writeErr(w, 404, "not_found", "Registry login not found.")
			return
		}
		if m == http.MethodDelete {
			delete(f.registries, seg[1])
			writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
		if s, ok := str("username"); ok {
			g.Username = s
		}
		if s, ok := str("token"); ok {
			g.Token = s
		}
		writeJSON(w, 200, map[string]any{"registry": g.out()})
	default:
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
	}
}

// DeleteRegistry removes a login behind the provider's back.
func (f *Fake) DeleteRegistry(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.registries, id)
}
