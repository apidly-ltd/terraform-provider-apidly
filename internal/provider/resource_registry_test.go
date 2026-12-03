package provider

import "testing"

func TestRegistryLifecycle(t *testing.T) {
	h := newHarness(t)
	r := NewRegistryResource()
	st, d := h.create(r, map[string]any{"host": "ghcr.io", "username": "ci", "token": "tok_abcd1234"})
	noErr(t, d)
	id := attrOf(t, st, "id").(string)
	eq(t, attrOf(t, st, "token_last4"), "1234", "last four of the token")
	eq(t, lastBody(t, h.f, "POST", "/registries")["host"], "ghcr.io", "host sent on create")

	st, d = h.update(r, st, map[string]any{"host": "ghcr.io", "username": "ci2", "token": "tok_abcd1234"})
	noErr(t, d)
	body := lastBody(t, h.f, "PATCH", "/registries/"+id)
	eq(t, body["username"], "ci2", "username sent")
	if _, ok := body["token"]; ok {
		t.Fatal("an unchanged token must not be sent again")
	}

	st, d = h.update(r, st, map[string]any{"host": "ghcr.io", "username": "ci2", "token": "tok_zzzz9999"})
	noErr(t, d)
	eq(t, attrOf(t, st, "token_last4"), "9999", "token changed in place")

	st2, gone, d := h.read(r, st)
	noErr(t, d)
	if gone {
		t.Fatal("login exists")
	}
	eq(t, attrOf(t, st2, "username"), "ci2", "read")

	imp, d := h.importState(NewRegistryResource(), id)
	noErr(t, d)
	eq(t, attrOf(t, imp, "host"), "ghcr.io", "import")

	h.f.DeleteRegistry(id)
	_, gone, d = h.read(r, st)
	noErr(t, d)
	if !gone {
		t.Fatal("a login deleted outside Terraform must leave the state")
	}
	noErr(t, h.delete(r, st)) // 404 counts as done
}
