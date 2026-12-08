package provider

// Acceptance tests (TF_ACC=1, real Terraform core, in-process stub) for apidly_api_key and apidly_budget_status.

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccAPIKeyMonthlyLimit(t *testing.T) {
	f := tfFake(t)
	cfg := func(name, scope, limit string) string {
		extra := ""
		if limit != "" {
			extra = fmt.Sprintf("monthly_limit_usd = %q", limit)
		}
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_api_key" "agent" {
  name  = %q
  scope = %q
  %s
}
`, name, scope, extra)
	}
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if n := f.Count("DELETE", "/api-keys/*"); n != 2 { // one in the console step, one by destroy
				return fmt.Errorf("the key was revoked %d times, want 2", n)
			}
			return nil
		},
		Steps: []resource.TestStep{
			// A fraction of a cent is refused before anything is created.
			{Config: cfg("agent", "servers", "0.001"), PlanOnly: true, ExpectError: errRE("fractions of a cent")},
			{Config: cfg("agent", "servers", "25"),
				Check: resource.ComposeTestCheckFunc(
					saveID("apidly_api_key.agent", &id),
					resource.TestCheckResourceAttr("apidly_api_key.agent", "monthly_limit_usd", "25"),
					resource.TestCheckResourceAttr("apidly_api_key.agent", "month_to_date_usd", "0.000000"),
					resource.TestMatchResourceAttr("apidly_api_key.agent", "secret", regexpMust(`^apd_live_`)),
				)},
			// Name, scope and limit change in place; the secret survives.
			{Config: cfg("agent-2", "read", "30.50"),
				ConfigPlanChecks: expectAction("apidly_api_key.agent", plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("apidly_api_key.agent", "name", "agent-2"),
					resource.TestCheckResourceAttr("apidly_api_key.agent", "scope", "read"),
					resource.TestCheckResourceAttr("apidly_api_key.agent", "monthly_limit_usd", "30.50"),
					resource.TestMatchResourceAttr("apidly_api_key.agent", "secret", regexpMust(`^apd_live_`)),
					fakeCheck(func() error {
						if n := f.Count("POST", "/api-keys"); n != 1 {
							return fmt.Errorf("created %d times", n)
						}
						return nil
					}),
				)},
			// The limit raised in the console shows up in the plan; apply puts it back.
			{PreConfig: func() { f.SetAPIKeyLimitCents(id, 9900) }, Config: cfg("agent-2", "read", "30.50"),
				ConfigPlanChecks: expectAction("apidly_api_key.agent", plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr("apidly_api_key.agent", "monthly_limit_usd", "30.50")},
			// Leaving the limit out removes it.
			{Config: cfg("agent-2", "read", ""),
				ConfigPlanChecks: expectAction("apidly_api_key.agent", plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckNoResourceAttr("apidly_api_key.agent", "monthly_limit_usd")},
			// Revoked in the console: the next apply creates it again, with a new secret.
			{PreConfig: func() {
				if err := f.Do("DELETE", "/api-keys/"+id, ""); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg("agent-2", "read", "10"),
				ConfigPlanChecks: expectAction("apidly_api_key.agent", plancheck.ResourceActionCreate), Check: saveID("apidly_api_key.agent", &id)},
			// Import: the secret cannot come back; the limit is read as the API spells it (10.000000).
			{ResourceName: "apidly_api_key.agent", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret", "monthly_limit_usd"}},
		},
	})
}

func TestAccBudgetStatus(t *testing.T) {
	f := tfFake(t)
	cfg := providerBlock(f) + `
resource "apidly_budget" "main" {
  monthly_budget_usd = "100"
}

data "apidly_budget_status" "now" {
  depends_on = [apidly_budget.main]
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg, PreConfig: func() { f.SetSpent(85_000_000) },
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.apidly_budget_status.now", "level", "critical"),
					resource.TestCheckResourceAttr("data.apidly_budget_status.now", "percent", "85"),
					resource.TestCheckResourceAttr("data.apidly_budget_status.now", "spent_usd", "85.000000"),
					resource.TestCheckResourceAttr("data.apidly_budget_status.now", "budget_usd", "100.000000"),
					resource.TestCheckResourceAttr("data.apidly_budget_status.now", "hard_stop", "false"),
					resource.TestCheckResourceAttr("data.apidly_budget_status.now", "month", "2026-11"),
				)},
		},
	})
}
