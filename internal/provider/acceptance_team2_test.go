package provider

// Acceptance tests (TF_ACC=1) for apidly_scheduled_action, apidly_alert and apidly_budget.

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/fakeapi"
)

const teamServerBlock = `
resource "apidly_server" "x" {
  label       = "scheduled"
  plan_id     = "plan_small"
  template_id = "tpl_pytorch"
  disk_gb     = 40
}
`

// ---- apidly_scheduled_action ----

func TestAccScheduledAction(t *testing.T) {
	f := tfFake(t)
	at := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	cfg := func(runAt time.Time, loc *time.Location, extra string) string {
		return providerBlock(f) + teamServerBlock + fmt.Sprintf(`
resource "apidly_scheduled_action" "night" {
  action    = "stop"
  server_id = apidly_server.x.id
  run_at    = %q
  %s
}
`, runAt.In(loc).Format(time.RFC3339), extra)
	}
	berlin := time.FixedZone("plus2", 2*3600)
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy:             noServersLeft(f),
		Steps: []resource.TestStep{
			{Config: cfg(at, time.UTC, `time_zone = "Europe/Berlin"`), Check: resource.ComposeTestCheckFunc(
				saveID("apidly_scheduled_action.night", &id),
				resource.TestCheckResourceAttr("apidly_scheduled_action.night", "status", "pending"),
				resource.TestCheckResourceAttr("apidly_scheduled_action.night", "time_zone", "Europe/Berlin"),
				resource.TestCheckResourceAttr("apidly_scheduled_action.night", "action", "stop"),
			)},
			// The same moment in another offset is no change at all: nothing is sent, and the configured text is kept.
			{Config: cfg(at, berlin, `time_zone = "Europe/Berlin"`), ConfigPlanChecks: expectAction("apidly_scheduled_action.night", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					if n := f.Count("POST", "/scheduled-actions"); n != 1 {
						return fmt.Errorf("scheduled %d times", n)
					}
					return nil
				})},
			{Config: cfg(at, berlin, `time_zone = "Europe/Berlin"`), PlanOnly: true},
			// Another moment replaces: the pending action is cancelled and a new one scheduled.
			{Config: cfg(at.Add(time.Hour), time.UTC, `time_zone = "Europe/Berlin"`), ConfigPlanChecks: expectAction("apidly_scheduled_action.night", plancheck.ResourceActionReplace),
				Check: resource.ComposeTestCheckFunc(saveID("apidly_scheduled_action.night", &id), fakeCheck(func() error {
					if n := f.Count("POST", "/scheduled-actions/*"); n != 1 {
						return fmt.Errorf("cancelled %d times", n)
					}
					return nil
				}))},
			// It ran: the state shows it, the plan stays empty and the action is never scheduled again.
			{PreConfig: func() { f.FinishScheduled(id, "done") }, Config: cfg(at.Add(time.Hour), time.UTC, `time_zone = "Europe/Berlin"`), PlanOnly: true},
			{Config: cfg(at.Add(time.Hour), time.UTC, `time_zone = "Europe/Berlin"`), Check: resource.TestCheckResourceAttr("apidly_scheduled_action.night", "status", "done")},
			// It dropped out of the list of recent actions: the last known state is kept, nothing is created again.
			{PreConfig: func() { f.ForgetScheduled(id) }, Config: cfg(at.Add(time.Hour), time.UTC, `time_zone = "Europe/Berlin"`), PlanOnly: true},
			// Destroying a finished action cancels nothing (checked after the run: still one cancel from the replacement).
			{Config: providerBlock(f) + teamServerBlock, Check: fakeCheck(func() error {
				if n := f.Count("POST", "/scheduled-actions/*"); n != 1 {
					return fmt.Errorf("cancel calls: %d", n)
				}
				return nil
			})},
		},
	})
}

func TestAccScheduledActionPendingDriftAndImport(t *testing.T) {
	f := tfFake(t)
	at := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Second)
	cfg := providerBlock(f) + teamServerBlock + fmt.Sprintf(`
resource "apidly_scheduled_action" "start" {
  action    = "start"
  server_id = apidly_server.x.id
  run_at    = %q
}

resource "apidly_scheduled_action" "again" {
  action        = "launch"
  deployment_id = apidly_server.x.deployment_id
  label         = "from-schedule"
  run_at        = %q
}
`, at.Format(time.RFC3339), at.Add(time.Hour).Format(time.RFC3339))
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if n := f.Count("POST", "/scheduled-actions/*"); n < 2 {
				return fmt.Errorf("only %d pending actions were cancelled on destroy", n)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: cfg, Check: resource.ComposeTestCheckFunc(saveID("apidly_scheduled_action.start", &id),
				resource.TestCheckResourceAttr("apidly_scheduled_action.again", "label", "from-schedule"),
				resource.TestCheckResourceAttrSet("apidly_scheduled_action.again", "deployment_id"))},
			// The idempotency key is sent on every create (tfFake also checks the whole run).
			// run_at comes back in UTC with milliseconds: the same moment, another spelling.
			{ResourceName: "apidly_scheduled_action.start", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"run_at"}},
			// Cancelled in the console: the state shows it and the plan stays empty (a one-time action is never revived).
			{PreConfig: func() {
				if err := f.Do("POST", "/scheduled-actions/"+id+"/cancel", ""); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg, PlanOnly: true},
			{Config: cfg, Check: resource.TestCheckResourceAttr("apidly_scheduled_action.start", "status", "cancelled")},
		},
	})
}

func TestAccScheduledActionErrors(t *testing.T) {
	f := tfFake(t)
	cfg := func(body string) string {
		return providerBlock(f) + teamServerBlock + "\nresource \"apidly_scheduled_action\" \"x\" {\n" + body + "\n}\n"
	}
	soon := time.Now().UTC().Add(10 * time.Second).Format(time.RFC3339)
	later := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg(fmt.Sprintf(`action = "stop"
run_at = %q`, later)), PlanOnly: true, ExpectError: errRE("needs server_id")},
			{Config: cfg(fmt.Sprintf(`action = "launch"
deployment_id = "dep"
server_id = "srv"
run_at = %q`, later)), PlanOnly: true, ExpectError: errRE("does not take server_id")},
			{Config: cfg(`action = "stop"
server_id = "srv"
run_at = "tomorrow"`), PlanOnly: true, ExpectError: errRE("RFC 3339")},
			// The API's window of 1 minute to 90 days is reported with what to do.
			{Config: cfg(fmt.Sprintf(`action = "stop"
server_id = apidly_server.x.id
run_at = %q`, soon)), ExpectError: errRE("between 1 minute and 90 days")},
			// A feature that is switched off.
			{PreConfig: func() {
				f.Script(&fakeapi.Scripted{Method: "POST", Path: "/scheduled-actions", Status: 404, Code: "feature_unavailable", Message: "Scheduled actions are off."})
			}, Config: cfg(fmt.Sprintf(`action = "stop"
server_id = apidly_server.x.id
run_at = %q`, later)), ExpectError: errRE("switched off for your account")},
		},
	})
}

// ---- apidly_alert ----

func TestAccAlert(t *testing.T) {
	f := tfFake(t)
	cfg := func(body string) string {
		return providerBlock(f) + teamServerBlock + "\nresource \"apidly_alert\" \"a\" {\n" + body + "\n}\n"
	}
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy:             noServersLeft(f),
		Steps: []resource.TestStep{
			// The API's defaults (5 percent, 30 minutes) are read back without a plan difference.
			{Config: cfg(`kind = "gpu_idle"
server_id = apidly_server.x.id`), Check: resource.ComposeTestCheckFunc(saveID("apidly_alert.a", &id),
				resource.TestCheckResourceAttr("apidly_alert.a", "threshold_percent", "5"),
				resource.TestCheckResourceAttr("apidly_alert.a", "minutes", "30"),
				resource.TestCheckResourceAttr("apidly_alert.a", "scope", "server"),
				resource.TestCheckResourceAttr("apidly_alert.a", "enabled", "true"),
				resource.TestCheckNoResourceAttr("apidly_alert.a", "amount_usd"))},
			{Config: cfg(`kind = "gpu_idle"
server_id = apidly_server.x.id`), PlanOnly: true},
			{Config: cfg(`kind = "gpu_idle"
server_id = apidly_server.x.id
threshold_percent = 10
minutes = 60
enabled = false`), ConfigPlanChecks: expectAction("apidly_alert.a", plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr("apidly_alert.a", "threshold_percent", "10"),
					resource.TestCheckResourceAttr("apidly_alert.a", "minutes", "60"),
					resource.TestCheckResourceAttr("apidly_alert.a", "enabled", "false"))},
			// Switched on in the console: the plan switches it off again.
			{PreConfig: func() {
				if err := f.Do("PATCH", "/alerts/"+id, `{"enabled":true}`); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg(`kind = "gpu_idle"
server_id = apidly_server.x.id
threshold_percent = 10
minutes = 60
enabled = false`), ConfigPlanChecks: expectAction("apidly_alert.a", plancheck.ResourceActionUpdate), Check: resource.TestCheckResourceAttr("apidly_alert.a", "enabled", "false")},
			{ResourceName: "apidly_alert.a", ImportState: true, ImportStateVerify: true},
			// Another kind is a new alert; the server_id is kept out so it covers the organization.
			{Config: cfg(`kind = "spend_today"
amount_usd = "50"`), ConfigPlanChecks: expectAction("apidly_alert.a", plancheck.ResourceActionReplace),
				Check: resource.ComposeTestCheckFunc(saveID("apidly_alert.a", &id), resource.TestCheckResourceAttr("apidly_alert.a", "scope", "organization"),
					resource.TestCheckResourceAttr("apidly_alert.a", "amount_usd", "50"),
					resource.TestCheckNoResourceAttr("apidly_alert.a", "threshold_percent"))},
			{Config: cfg(`kind = "spend_today"
amount_usd = "50"`), PlanOnly: true},
			{Config: cfg(`kind = "spend_today"
amount_usd = "75.50"`), ConfigPlanChecks: expectAction("apidly_alert.a", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					for _, r := range f.Requests() {
						if r.Method == "PATCH" && r.Path == "/alerts/"+id && fmt.Sprint(r.Body["amountCents"]) != "7550" {
							return fmt.Errorf("amountCents = %v", r.Body["amountCents"])
						}
					}
					return nil
				})},
			// Deleted in the console: created again.
			{PreConfig: func() {
				if err := f.Do("DELETE", "/alerts/"+id, ""); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg(`kind = "spend_today"
amount_usd = "75.50"`), ConfigPlanChecks: expectAction("apidly_alert.a", plancheck.ResourceActionCreate)},
		},
	})
}

func TestAccAlertConfigErrors(t *testing.T) {
	f := tfFake(t)
	cfg := func(body string) string {
		return providerBlock(f) + "\nresource \"apidly_alert\" \"a\" {\n" + body + "\n}\n"
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg(`kind = "spend_today"`), PlanOnly: true, ExpectError: errRE("needs amount_usd")},
			{Config: cfg(`kind = "disk_full"
minutes = 30`), PlanOnly: true, ExpectError: errRE("does not take minutes")},
			{Config: cfg(`kind = "server_stopped"
threshold_percent = 50`), PlanOnly: true, ExpectError: errRE("does not take threshold_percent")},
			{Config: cfg(`kind = "spend_today"
amount_usd = "0.50"`), PlanOnly: true, ExpectError: errRE("out of range")},
			{Config: cfg(`kind = "spend_today"
amount_usd = "10.005"`), PlanOnly: true, ExpectError: errRE("fractions of a cent")},
			{Config: cfg(`kind = "gpu_idle"
minutes = 7`), PlanOnly: true, ExpectError: errRE("minutes")},
		},
	})
}

// ---- apidly_budget ----

func TestAccBudget(t *testing.T) {
	f := tfFake(t)
	cfg := func(body string) string {
		return providerBlock(f) + "\nresource \"apidly_budget\" \"b\" {\n" + body + "\n}\n"
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if m, hard, _ := f.Budget(); m != nil || hard {
				return fmt.Errorf("the budget was not cleared on destroy: %v %v", m, hard)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: cfg(`monthly_budget_usd = "500"
alert_thresholds = [50, 100]
low_balance_usd = "10.50"`), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("apidly_budget.b", "id", "budget"),
				resource.TestCheckResourceAttr("apidly_budget.b", "monthly_budget_usd", "500"),
				resource.TestCheckResourceAttr("apidly_budget.b", "hard_stop", "false"),
				resource.TestCheckResourceAttr("apidly_budget.b", "alert_thresholds.#", "2"),
				fakeCheck(func() error {
					if m, _, _ := f.Budget(); m == nil || *m != 500_000_000 {
						return fmt.Errorf("budget micros %v", m)
					}
					return nil
				}))},
			{Config: cfg(`monthly_budget_usd = "500"
alert_thresholds = [50, 100]
low_balance_usd = "10.50"`), PlanOnly: true},
			// Hard stop needs the confirmation, in the configuration and in the request.
			{Config: cfg(`monthly_budget_usd = "500"
hard_stop = true`), PlanOnly: true, ExpectError: errRE("Confirm the hard stop")},
			{Config: cfg(`hard_stop = true
confirm_hard_stop = true`), PlanOnly: true, ExpectError: errRE("needs a budget")},
			{Config: cfg(`monthly_budget_usd = "750.25"
alert_thresholds = [50, 100]
hard_stop = true
confirm_hard_stop = true`), ConfigPlanChecks: expectAction("apidly_budget.b", plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("apidly_budget.b", "hard_stop", "true"),
					// low_balance_usd left out: cleared.
					resource.TestCheckNoResourceAttr("apidly_budget.b", "low_balance_usd"))},
			// Changed in the console: the plan puts it back.
			{PreConfig: func() {
				if err := f.Do("PUT", "/budget", `{"monthlyBudgetCents":99900}`); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg(`monthly_budget_usd = "750.25"
alert_thresholds = [50, 100]
hard_stop = true
confirm_hard_stop = true`), ConfigPlanChecks: expectAction("apidly_budget.b", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					if m, _, _ := f.Budget(); m == nil || *m != 750_250_000 {
						return fmt.Errorf("budget micros %v", m)
					}
					return nil
				})},
			// Left out: no budget, and the thresholds stay.
			{Config: cfg(``), ConfigPlanChecks: expectAction("apidly_budget.b", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					m, hard, th := f.Budget()
					if m != nil || hard || len(th) != 2 {
						return fmt.Errorf("budget %v hard %v thresholds %v", m, hard, th)
					}
					return nil
				})},
			{Config: cfg(``), PlanOnly: true},
			{ResourceName: "apidly_budget.b", ImportState: true, ImportStateId: "anything", ImportStateVerify: true, ImportStateVerifyIgnore: []string{"confirm_hard_stop"}},
		},
	})
}

func TestAccBudgetErrors(t *testing.T) {
	f := tfFake(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerBlock(f) + `
resource "apidly_budget" "b" {
  monthly_budget_usd = "100.005"
}
`, PlanOnly: true, ExpectError: errRE("fractions of a cent")},
			{Config: providerBlock(f) + `
resource "apidly_budget" "b" {
  alert_thresholds = [60]
}
`, PlanOnly: true, ExpectError: errRE("60")},
			{PreConfig: func() {
				f.Script(&fakeapi.Scripted{Method: "PUT", Path: "/budget", Status: 403, Code: "insufficient_scope", Message: "Needs the full scope."})
			}, Config: providerBlock(f) + `
resource "apidly_budget" "b" {
  monthly_budget_usd = "100"
}
`, ExpectError: errRE("does not have the .full. scope")},
		},
	})
}
