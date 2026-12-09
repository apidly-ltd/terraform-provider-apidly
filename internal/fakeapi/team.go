package fakeapi

// Webhooks, secrets, variable sets, scheduled actions, alerts and the budget: the operations of the OpenAPI snapshot
// the provider's team resources call. Limits follow the snapshot (names, lengths, enums) and the route handlers in
// the API server Values of secrets and variables are kept only so tests can see what was sent; they are
// never returned, as in the API.

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/launchinput"
)

type webhookRec struct {
	ID, URL, Format, Description, Secret string
	Events                               []string
	Active                               bool
	DisabledReason                       *string
	Failures                             int64
}

type secretRec struct {
	Name, Value string
	Updated     string
}

type varSetRec struct {
	ID, Name string
	Vars     map[string]string
}

type schedRec struct {
	ID, Action, Status, RunAt, TimeZone, ServerID, DeploymentID, Label, Result string
	Created                                                                    string
	Hidden                                                                     bool
}

type alertRec struct {
	ID, Kind, ServerID string
	Threshold, Minutes *int64
	AmountMicros       *int64
	Enabled            bool
	State              string
	Created            string
}

type budgetRec struct {
	MonthlyMicros, LowMicros *int64
	Thresholds               []int64
	HardStop                 bool
}

type teamState struct {
	webhooks    map[string]*webhookRec
	webhookSeq  []string
	secrets     map[string]*secretRec
	varSets     map[string]*varSetRec
	varSetSeq   []string
	sched       map[string]*schedRec
	schedSeq    []string
	alerts      map[string]*alertRec
	alertSeq    []string
	budget      budgetRec
	secretInUse map[string]bool
	apiKeys     map[string]*apiKeyRec
	apiKeySeq   []string
	spent       int64
}

func (f *Fake) team() *teamState {
	if f.tm.webhooks == nil {
		f.tm = teamState{webhooks: map[string]*webhookRec{}, secrets: map[string]*secretRec{}, varSets: map[string]*varSetRec{},
			sched: map[string]*schedRec{}, alerts: map[string]*alertRec{}, apiKeys: map[string]*apiKeyRec{}, budget: budgetRec{Thresholds: []int64{50, 80, 100}}}
	}
	return &f.tm
}

// webhookEvents are the event types a new subscription may select (the deprecated names are refused, as the API does).
var webhookEvents = strings.Fields(`server.requested server.approved server.rejected server.cancelled server.provisioning
server.running server.stopped server.interrupted server.failed server.destroyed server.resumed server.offline server.back_online
server.disk_low server.gpu_idle server.rental_ending server.rental_ended plan.available endpoint.created endpoint.paused
endpoint.resumed endpoint.stopped endpoint.deleted endpoint.scaled endpoint.job.completed endpoint.key_limit_reached payment.failed balance.low
balance.exhausted balance.topped_up invoice.created budget.threshold alert.triggered member.invited member.joined member.removed
api_key.created api_key.revoked api_key.rotated api_key.updated transfer.completed transfer.failed transfer.unverified
volume.created volume.deleted`)

var chatHosts = map[string]string{"slack": "https://hooks.slack.com/", "discord": "https://discord.com/api/webhooks/", "teams": "https://outlook.office.com/webhook/"}

var (
	secretNameRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	varSetNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$`)
)

func asStrings(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, x := range arr {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// ---- webhooks ----

func (w *webhookRec) out(withSecret bool) map[string]any {
	hint := w.Secret
	if len(hint) > 4 {
		hint = hint[len(hint)-4:]
	}
	m := map[string]any{"id": w.ID, "url": w.URL, "format": w.Format, "events": w.Events, "description": w.Description, "active": w.Active,
		"disabledReason": w.DisabledReason, "secretHint": hint, "consecutiveFailures": w.Failures, "lastDeliveryAt": nil, "lastSuccessAt": nil, "createdAt": now()}
	if withSecret {
		m["secret"] = w.Secret
	}
	return m
}

// checkWebhookBody validates the keys present; false when it answered 400.
func checkWebhookBody(w http.ResponseWriter, body map[string]any, rec *webhookRec) bool {
	if v, ok := body["url"]; ok {
		s, isStr := v.(string)
		if !isStr || s == "" || len(s) > 2048 {
			writeBodyErr(w, "url", "Must be 1 to 2048 characters.")
			return false
		}
		rec.URL = s
	}
	if v, ok := body["format"]; ok {
		s, _ := v.(string)
		if s != "json" && chatHosts[s] == "" {
			writeBodyErr(w, "format", "Invalid option.")
			return false
		}
		rec.Format = s
	}
	if v, ok := body["description"]; ok {
		s, isStr := v.(string)
		if !isStr || len([]rune(s)) > 120 {
			writeBodyErr(w, "description", "Must be at most 120 characters.")
			return false
		}
		rec.Description = s
	}
	if v, ok := body["events"]; ok {
		ev, isArr := asStrings(v)
		if !isArr || len(ev) < 1 || len(ev) > 46 {
			writeBodyErr(w, "events", "Choose 1 to 46 event types.")
			return false
		}
		for _, e := range ev {
			if !contains(webhookEvents, e) {
				writeBodyErr(w, "events", "Invalid option: "+e)
				return false
			}
		}
		rec.Events = ev
	}
	if v, ok := body["active"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			writeBodyErr(w, "active", "Must be true or false.")
			return false
		}
		rec.Active = b
		if b {
			rec.DisabledReason, rec.Failures = nil, 0
		}
	}
	if prefix := chatHosts[rec.Format]; prefix != "" && !strings.HasPrefix(rec.URL, prefix) {
		writeFieldsErr(w, "url_not_chat_webhook", "url", "The address is not "+rec.Format+"'s incoming-webhook address.")
		return false
	}
	return true
}

func (f *Fake) webhooksRoute(w http.ResponseWriter, m string, seg []string, body map[string]any) {
	t := f.team()
	switch {
	case len(seg) == 1 && m == http.MethodGet:
		items := []any{}
		for _, id := range t.webhookSeq {
			if rec, ok := t.webhooks[id]; ok {
				items = append(items, rec.out(false))
			}
		}
		writeJSON(w, 200, map[string]any{"webhooks": items, "events": webhookEvents, "max": 20})
	case len(seg) == 1 && m == http.MethodPost:
		for _, k := range []string{"url", "events"} {
			if _, ok := body[k]; !ok {
				writeBodyErr(w, k, "Required.")
				return
			}
		}
		rec := &webhookRec{Format: "json", Active: true}
		if !checkWebhookBody(w, body, rec) {
			return
		}
		rec.ID = f.nextID("whk")
		rec.Secret = "whsec_fake" + strconv.Itoa(f.seq) + "abcd"
		t.webhooks[rec.ID] = rec
		t.webhookSeq = append(t.webhookSeq, rec.ID)
		o := rec.out(true)
		writeJSON(w, 201, map[string]any{"webhook": o, "endpoint": o, "secret": rec.Secret})
	case len(seg) == 2 && (m == http.MethodPatch || m == http.MethodDelete):
		rec, ok := t.webhooks[seg[1]]
		if !ok {
			writeErr(w, 404, "not_found", "Webhook not found.")
			return
		}
		if m == http.MethodDelete {
			delete(t.webhooks, seg[1])
			writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
		next := *rec
		if !checkWebhookBody(w, body, &next) {
			return
		}
		*rec = next
		writeJSON(w, 200, map[string]any{"webhook": rec.out(false)})
	default:
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
	}
}

// DisableWebhook marks an endpoint inactive as the platform does after repeated failed deliveries.
func (f *Fake) DisableWebhook(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if rec, ok := f.team().webhooks[id]; ok {
		reason := "too_many_failures"
		rec.Active, rec.DisabledReason, rec.Failures = false, &reason, 10
	}
}

// ---- secrets ----

func (f *Fake) secretsRoute(w http.ResponseWriter, r *http.Request, m string, seg []string, body map[string]any) {
	t := f.team()
	if len(seg) != 1 {
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
		return
	}
	switch m {
	case http.MethodGet:
		names := make([]string, 0, len(t.secrets))
		for n := range t.secrets {
			names = append(names, n)
		}
		sort.Strings(names)
		items := []any{}
		for _, n := range names {
			s := t.secrets[n]
			items = append(items, map[string]any{"name": s.Name, "last4": last4(s.Value), "updatedAt": s.Updated})
		}
		writeJSON(w, 200, map[string]any{"secrets": items})
	case http.MethodPut:
		name, _ := body["name"].(string)
		value, _ := body["value"].(string)
		if !secretNameRE.MatchString(name) {
			writeBodyErr(w, "name", "Use capital letters, digits and underscores, starting with a letter (up to 64).")
			return
		}
		if n := len([]rune(value)); n < 1 || n > 4096 {
			writeBodyErr(w, "value", "Must be 1 to 4096 characters.")
			return
		}
		_, exists := t.secrets[name]
		t.secrets[name] = &secretRec{Name: name, Value: value, Updated: now()}
		writeJSON(w, 200, map[string]any{"name": name, "created": !exists})
	case http.MethodDelete:
		name := r.URL.Query().Get("name")
		if _, ok := t.secrets[name]; !ok {
			writeErr(w, 404, "not_found", "Secret not found.")
			return
		}
		if t.secretInUse[name] {
			writeErr(w, 409, "secret_in_use", "A template or a server request still references this secret.")
			return
		}
		delete(t.secrets, name)
		writeJSON(w, 200, map[string]any{"deleted": true})
	default:
		writeErr(w, 405, "method_not_allowed", "Method not allowed.")
	}
}

func last4(s string) string {
	r := []rune(s)
	if len(r) > 4 {
		r = r[len(r)-4:]
	}
	return string(r)
}

// SecretValue returns the stored value of an organization secret (tests only; the API never returns it).
func (f *Fake) SecretValue(name string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.team().secrets[name]
	if !ok {
		return "", false
	}
	return s.Value, true
}

// SetSecretInUse makes DELETE /secrets answer 409 secret_in_use for name.
func (f *Fake) SetSecretInUse(name string, inUse bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.team()
	if t.secretInUse == nil {
		t.secretInUse = map[string]bool{}
	}
	t.secretInUse[name] = inUse
}

// ---- variable sets ----

func (v *varSetRec) out() map[string]any {
	names := make([]string, 0, len(v.Vars))
	for n := range v.Vars {
		names = append(names, n)
	}
	sort.Strings(names)
	return map[string]any{"id": v.ID, "name": v.Name, "variableNames": names, "createdAt": now(), "updatedAt": now()}
}

func (f *Fake) varSetByIDOrName(key string) *varSetRec {
	t := f.team()
	if v, ok := t.varSets[key]; ok {
		return v
	}
	for _, v := range t.varSets {
		if v.Name == key {
			return v
		}
	}
	return nil
}

func checkVarName(w http.ResponseWriter, name string) bool {
	if launchinput.EnvSentence(name, "") != "" {
		writeBodyErr(w, "variables."+name, "Variable names are letters, digits and underscores, up to 64 characters.")
		return false
	}
	return true
}

func (f *Fake) variableSetsRoute(w http.ResponseWriter, m string, seg []string, body map[string]any) {
	t := f.team()
	switch {
	case len(seg) == 1 && m == http.MethodGet:
		items := []any{}
		for _, id := range t.varSetSeq {
			if v, ok := t.varSets[id]; ok {
				items = append(items, v.out())
			}
		}
		writeJSON(w, 200, map[string]any{"variableSets": items})
	case len(seg) == 1 && m == http.MethodPost:
		name, _ := body["name"].(string)
		vars, _ := body["variables"].(map[string]any)
		if !varSetNameRE.MatchString(name) {
			writeBodyErr(w, "name", "1 to 48 letters, digits, '.', '_' or '-'.")
			return
		}
		if len(vars) < 1 || len(vars) > 50 {
			writeBodyErr(w, "variables", "Give 1 to 50 variables.")
			return
		}
		rec := &varSetRec{Name: name, Vars: map[string]string{}}
		for k, v := range vars {
			s, ok := v.(string)
			if !ok || !checkVarName(w, k) {
				if !ok {
					writeBodyErr(w, "variables."+k, "Must be a string.")
				}
				return
			}
			rec.Vars[k] = s
		}
		if f.varSetByIDOrName(name) != nil {
			writeErr(w, 409, "name_taken", "A variable set with this name already exists.")
			return
		}
		if len(t.varSets) >= 50 {
			writeErr(w, 409, "limit_reached", "At most 50 variable sets per organization.")
			return
		}
		rec.ID = f.nextID("vset")
		t.varSets[rec.ID] = rec
		t.varSetSeq = append(t.varSetSeq, rec.ID)
		writeJSON(w, 201, map[string]any{"variableSet": rec.out()})
	case len(seg) == 2:
		rec := f.varSetByIDOrName(seg[1])
		if rec == nil {
			writeErr(w, 404, "not_found", "Variable set not found.")
			return
		}
		switch m {
		case http.MethodGet:
			writeJSON(w, 200, map[string]any{"variableSet": rec.out()})
		case http.MethodDelete:
			delete(t.varSets, rec.ID)
			writeJSON(w, 200, map[string]any{"deleted": true})
		case http.MethodPatch:
			next := &varSetRec{ID: rec.ID, Name: rec.Name, Vars: copyStrMap(rec.Vars)}
			if v, ok := body["name"]; ok {
				name, _ := v.(string)
				if !varSetNameRE.MatchString(name) {
					writeBodyErr(w, "name", "1 to 48 letters, digits, '.', '_' or '-'.")
					return
				}
				if other := f.varSetByIDOrName(name); other != nil && other.ID != rec.ID {
					writeErr(w, 409, "name_taken", "A variable set with this name already exists.")
					return
				}
				next.Name = name
			}
			if v, ok := body["variables"]; ok {
				vars, _ := v.(map[string]any)
				for k, val := range vars {
					if !checkVarName(w, k) {
						return
					}
					if val == nil {
						delete(next.Vars, k)
						continue
					}
					s, isStr := val.(string)
					if !isStr {
						writeBodyErr(w, "variables."+k, "Must be a string or null.")
						return
					}
					next.Vars[k] = s
				}
			}
			if len(next.Vars) < 1 {
				writeErr(w, 409, "invalid_state", "A set keeps at least one variable.")
				return
			}
			*rec = *next
			writeJSON(w, 200, map[string]any{"variableSet": rec.out()})
		default:
			writeErr(w, 405, "method_not_allowed", "Method not allowed.")
		}
	default:
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
	}
}

// VariableSetValues returns the stored values of a set (tests only).
func (f *Fake) VariableSetValues(id string) (map[string]string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.team().varSets[id]
	if !ok {
		return nil, false
	}
	return copyStrMap(v.Vars), true
}

// ---- scheduled actions ----

func (s *schedRec) out(f *Fake) map[string]any {
	m := map[string]any{"id": s.ID, "action": s.Action, "status": s.Status, "runAt": s.RunAt, "timeZone": s.TimeZone,
		"server": nil, "deployment": nil, "label": nil, "resultCode": nil, "resultDeploymentId": nil, "createdAt": s.Created, "finishedAt": nil}
	if s.ServerID != "" {
		m["server"] = map[string]any{"id": s.ServerID, "name": "server"}
	}
	if s.DeploymentID != "" {
		m["deployment"] = map[string]any{"id": s.DeploymentID, "label": "request"}
	}
	if s.Label != "" {
		m["label"] = s.Label
	}
	if s.Result != "" {
		m["resultCode"] = s.Result
	}
	if s.Status == "done" || s.Status == "failed" || s.Status == "cancelled" {
		m["finishedAt"] = now()
	}
	return m
}

func (f *Fake) scheduledRoute(w http.ResponseWriter, r *http.Request, m string, seg []string, body map[string]any) {
	t := f.team()
	switch {
	case len(seg) == 1 && m == http.MethodGet:
		q := r.URL.Query()
		items := []any{}
		for _, pending := range []bool{true, false} {
			for _, id := range t.schedSeq {
				s := t.sched[id]
				if s.Hidden || (s.Status == "pending") != pending {
					continue
				}
				if st := q.Get("status"); st != "" && st != s.Status {
					continue
				}
				if sv := q.Get("serverId"); sv != "" && sv != s.ServerID {
					continue
				}
				items = append(items, s.out(f))
			}
		}
		writeJSON(w, 200, map[string]any{"scheduledActions": items})
	case len(seg) == 1 && m == http.MethodPost:
		action, _ := body["action"].(string)
		if !contains([]string{"start", "stop", "destroy", "launch"}, action) {
			writeBodyErr(w, "action", "Invalid option.")
			return
		}
		runAtRaw, _ := body["runAt"].(string)
		at, err := time.Parse(time.RFC3339Nano, runAtRaw)
		if err != nil {
			writeBodyErr(w, "runAt", "Invalid ISO datetime.")
			return
		}
		if d := time.Until(at); d < time.Minute || d > 90*24*time.Hour {
			writeFieldsErr(w, "invalid_run_time", "runAt", "The time must be 1 minute to 90 days from now.")
			return
		}
		rec := &schedRec{Action: action, Status: "pending", RunAt: at.UTC().Format("2006-01-02T15:04:05.000Z"), TimeZone: "UTC", Created: now()}
		if v, ok := body["timeZone"].(string); ok && v != "" {
			rec.TimeZone = v
		}
		if action == "launch" {
			rec.DeploymentID, _ = body["deploymentId"].(string)
			rec.Label, _ = body["label"].(string)
			if _, ok := f.deployments[rec.DeploymentID]; !ok {
				writeErr(w, 404, "not_found", "Request not found.")
				return
			}
		} else {
			rec.ServerID, _ = body["serverId"].(string)
			if s, ok := f.servers[rec.ServerID]; !ok || s.deleted {
				writeErr(w, 404, "not_found", "Server not found.")
				return
			}
		}
		if n := f.countPending(); n >= 50 {
			writeErr(w, 409, "too_many_scheduled", "50 actions are waiting.")
			return
		}
		rec.ID = f.nextID("sch")
		t.sched[rec.ID] = rec
		t.schedSeq = append(t.schedSeq, rec.ID)
		writeJSON(w, 201, map[string]any{"scheduledAction": rec.out(f)})
	case len(seg) == 3 && seg[2] == "cancel" && m == http.MethodPost:
		rec, ok := t.sched[seg[1]]
		if !ok {
			writeErr(w, 404, "not_found", "Scheduled action not found.")
			return
		}
		if rec.Status != "pending" {
			writeErr(w, 409, "not_cancellable", "The action already ran, failed or was cancelled.")
			return
		}
		rec.Status = "cancelled"
		writeJSON(w, 200, map[string]any{"scheduledAction": rec.out(f)})
	default:
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
	}
}

func (f *Fake) countPending() int {
	n := 0
	for _, s := range f.team().sched {
		if s.Status == "pending" {
			n++
		}
	}
	return n
}

// FinishScheduled marks a scheduled action finished (status done, failed or cancelled), as the platform does at run time.
func (f *Fake) FinishScheduled(id, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.team().sched[id]; ok {
		s.Status = status
		if status == "failed" {
			s.Result = "insufficient_balance"
		}
	}
}

// ForgetScheduled drops a finished action from the listing, as when it falls out of "the latest finished".
func (f *Fake) ForgetScheduled(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.team().sched[id]; ok {
		s.Hidden = true
	}
}

// ---- alerts ----

var alertKinds = []string{"gpu_idle", "disk_full", "gpu_memory", "server_stopped", "spend_today"}

func (a *alertRec) out() map[string]any {
	scope := "organization"
	var sid any
	if a.ServerID != "" {
		scope, sid = "server", a.ServerID
	}
	m := map[string]any{"id": a.ID, "kind": a.Kind, "serverId": sid, "scope": scope, "thresholdPercent": nil, "minutes": nil,
		"amountMicros": nil, "amountUsd": nil, "enabled": a.Enabled, "state": a.State, "triggeredServerIds": []any{}, "lastTriggeredAt": nil, "createdAt": a.Created}
	if a.Threshold != nil {
		m["thresholdPercent"] = *a.Threshold
	}
	if a.Minutes != nil {
		m["minutes"] = *a.Minutes
	}
	if a.AmountMicros != nil {
		m["amountMicros"] = strconv.FormatInt(*a.AmountMicros, 10)
		m["amountUsd"] = fmt.Sprintf("%d.%06d", *a.AmountMicros/1_000_000, *a.AmountMicros%1_000_000)
	}
	return m
}

func intField(v any) (int64, bool) {
	n, ok := v.(float64)
	if !ok || n != float64(int64(n)) {
		return 0, false
	}
	return int64(n), true
}

// applyAlertBody applies thresholdPercent, minutes, amountCents and enabled; false when it answered 400.
func applyAlertBody(w http.ResponseWriter, body map[string]any, a *alertRec) bool {
	if v, ok := body["thresholdPercent"]; ok {
		n, isInt := intField(v)
		if !isInt || n < 1 || n > 99 {
			writeBodyErr(w, "thresholdPercent", "Must be a whole number from 1 to 99.")
			return false
		}
		a.Threshold = &n
	}
	if v, ok := body["minutes"]; ok {
		n, isInt := intField(v)
		if !isInt || !containsInt([]int64{10, 15, 30, 60, 120, 240, 480, 720, 1440}, n) {
			writeBodyErr(w, "minutes", "Invalid option.")
			return false
		}
		a.Minutes = &n
	}
	if v, ok := body["amountCents"]; ok {
		n, isInt := intField(v)
		if !isInt || n < 100 || n > 10_000_000 {
			writeBodyErr(w, "amountCents", "Must be a whole number of cents from 100 to 10000000.")
			return false
		}
		micros := n * 10_000
		a.AmountMicros = &micros
	}
	if v, ok := body["enabled"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			writeBodyErr(w, "enabled", "Must be true or false.")
			return false
		}
		a.Enabled = b
	}
	return true
}

func containsInt(list []int64, n int64) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}

func (f *Fake) alertsRoute(w http.ResponseWriter, m string, seg []string, body map[string]any) {
	t := f.team()
	switch {
	case len(seg) == 1 && m == http.MethodGet:
		items := []any{}
		for _, id := range t.alertSeq {
			if a, ok := t.alerts[id]; ok {
				items = append(items, a.out())
			}
		}
		writeJSON(w, 200, map[string]any{"alerts": items})
	case len(seg) == 1 && m == http.MethodPost:
		kind, _ := body["kind"].(string)
		if !contains(alertKinds, kind) {
			writeBodyErr(w, "kind", "Invalid option.")
			return
		}
		a := &alertRec{Kind: kind, Enabled: true, State: "ok", Created: now()}
		def := func(p **int64, v int64) { *p = &v }
		switch kind {
		case "gpu_idle":
			def(&a.Threshold, 5)
			def(&a.Minutes, 30)
		case "disk_full", "gpu_memory":
			def(&a.Threshold, 90)
		}
		if !applyAlertBody(w, body, a) {
			return
		}
		if kind == "spend_today" && a.AmountMicros == nil {
			writeBodyErr(w, "amountCents", "A spend alert needs an amount.")
			return
		}
		if sid, ok := body["serverId"].(string); ok && sid != "" {
			if s, exists := f.servers[sid]; !exists || s.deleted {
				writeErr(w, 404, "not_found", "Server not found.")
				return
			}
			a.ServerID = sid
		}
		if len(t.alerts) >= 50 {
			writeErr(w, 409, "too_many_alerts", "At most 50 alerts.")
			return
		}
		a.ID = f.nextID("alr")
		t.alerts[a.ID] = a
		t.alertSeq = append(t.alertSeq, a.ID)
		writeJSON(w, 201, map[string]any{"alert": a.out()})
	case len(seg) == 2:
		a, ok := t.alerts[seg[1]]
		if !ok {
			writeErr(w, 404, "not_found", "Alert not found.")
			return
		}
		switch m {
		case http.MethodGet:
			writeJSON(w, 200, map[string]any{"alert": a.out()})
		case http.MethodDelete:
			delete(t.alerts, a.ID)
			writeJSON(w, 200, map[string]any{"deleted": true, "id": a.ID})
		case http.MethodPatch:
			next := *a
			if !applyAlertBody(w, body, &next) {
				return
			}
			next.State = "ok"
			*a = next
			writeJSON(w, 200, map[string]any{"alert": a.out()})
		default:
			writeErr(w, 405, "method_not_allowed", "Method not allowed.")
		}
	default:
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
	}
}

// ---- budget ----

func (b *budgetRec) out() map[string]any {
	micros := func(p *int64) (any, any) {
		if p == nil {
			return nil, nil
		}
		return strconv.FormatInt(*p, 10), fmt.Sprintf("%d.%06d", *p/1_000_000, *p%1_000_000)
	}
	bm, bu := micros(b.MonthlyMicros)
	lm, lu := micros(b.LowMicros)
	level := "none"
	if b.MonthlyMicros != nil {
		level = "ok"
	}
	return map[string]any{"monthlyBudgetMicros": bm, "monthlyBudgetUsd": bu, "alertThresholds": b.Thresholds, "hardStop": b.HardStop,
		"lowBalanceThresholdMicros": lm, "lowBalanceThresholdUsd": lu, "level": level, "month": "2026-11", "percent": 0,
		"spentMicros": "0", "spentUsd": "0.000000", "members": nil}
}

func (f *Fake) budgetRoute(w http.ResponseWriter, m string, seg []string, body map[string]any) {
	b := &f.team().budget
	if len(seg) == 2 && seg[1] == "status" && m == http.MethodGet {
		spent := f.team().spent
		level, pct := "none", 0.0
		var bm, bu any
		if b.MonthlyMicros != nil {
			bm, bu = strconv.FormatInt(*b.MonthlyMicros, 10), fmt.Sprintf("%d.%06d", *b.MonthlyMicros/1_000_000, *b.MonthlyMicros%1_000_000)
			pct = float64(spent) * 100 / float64(*b.MonthlyMicros)
			switch {
			case pct >= 100:
				level = "reached"
			case pct >= 80:
				level = "critical"
			case pct >= 50:
				level = "warn"
			default:
				level = "ok"
			}
		}
		writeJSON(w, 200, map[string]any{"status": map[string]any{"month": "2026-11", "level": level, "percent": pct, "hardStop": b.HardStop,
			"spentMicros": strconv.FormatInt(spent, 10), "spentUsd": fmt.Sprintf("%d.%06d", spent/1_000_000, spent%1_000_000), "budgetMicros": bm, "budgetUsd": bu}})
		return
	}
	if len(seg) != 1 {
		writeErr(w, 500, "fake_unknown_path", "fakeapi: unknown path "+m+" /"+strings.Join(seg, "/"))
		return
	}
	switch m {
	case http.MethodGet:
		writeJSON(w, 200, b.out())
	case http.MethodPut:
		next := *b
		cents := func(key string, dst **int64) bool {
			v, ok := body[key]
			if !ok {
				return true
			}
			if v == nil {
				*dst = nil
				return true
			}
			n, isInt := intField(v)
			if !isInt || n <= 0 || n > 100_000_000 {
				writeBodyErr(w, key, "Must be a positive whole number of cents.")
				return false
			}
			micros := n * 10_000
			*dst = &micros
			return true
		}
		if !cents("monthlyBudgetCents", &next.MonthlyMicros) || !cents("lowBalanceCents", &next.LowMicros) {
			return
		}
		if v, ok := body["alertThresholds"]; ok {
			arr, _ := v.([]any)
			if len(arr) < 1 || len(arr) > 3 {
				writeBodyErr(w, "alertThresholds", "Give 1 to 3 levels.")
				return
			}
			th := []int64{}
			for _, x := range arr {
				n, isInt := intField(x)
				if !isInt || !containsInt([]int64{50, 80, 100}, n) {
					writeBodyErr(w, "alertThresholds", "Alert levels are 50, 80 or 100 (percent of the budget)")
					return
				}
				th = append(th, n)
			}
			sort.Slice(th, func(i, j int) bool { return th[i] < th[j] })
			next.Thresholds = th
		}
		if v, ok := body["hardStop"].(bool); ok {
			if v && body["confirmHardStop"] != true {
				writeBodyErr(w, "confirmHardStop", "Confirm that servers will be stopped when the budget is reached")
				return
			}
			next.HardStop = v
		}
		if next.MonthlyMicros == nil {
			next.HardStop = false // no budget, no hard stop
		}
		*b = next
		writeJSON(w, 200, b.out())
	default:
		writeErr(w, 405, "method_not_allowed", "Method not allowed.")
	}
}

// Budget returns the stored monthly budget in micros (nil = none), the hard-stop switch and the alert levels (tests only).
func (f *Fake) Budget() (monthlyMicros *int64, hardStop bool, thresholds []int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b := f.team().budget
	return b.MonthlyMicros, b.HardStop, append([]int64(nil), b.Thresholds...)
}
