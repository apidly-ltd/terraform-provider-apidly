package provider

// The endpoint's monthly spending cap: monthly_spend_cap_usd, resume_at_new_month and release_stopped_at_cap.

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

func TestEndpointMonthlySpendCap(t *testing.T) {
	h := newHarness(t)
	r := NewEndpointResource()

	st, d := h.create(r, manualEndpoint(nil))
	noErr(t, d)
	body := lastBody(t, h.f, "POST", "/endpoints")
	for _, k := range []string{"monthlySpendCapUsd", "resumeAtNewMonth", "releaseStoppedAtCap"} {
		if _, ok := body[k]; ok {
			t.Fatalf("%s left out must not be sent: %v", k, body)
		}
	}
	eq(t, attrOf(t, st, "monthly_spend_cap_usd"), nil, "no cap")
	eq(t, attrOf(t, st, "resume_at_new_month"), false, "API default")
	eq(t, attrOf(t, st, "release_stopped_at_cap"), false, "API default")

	st, d = h.create(r, manualEndpoint(map[string]any{"name": "chat2", "monthly_spend_cap_usd": "50", "resume_at_new_month": true, "release_stopped_at_cap": true}))
	noErr(t, d)
	id := attrOf(t, st, "id").(string)
	body = lastBody(t, h.f, "POST", "/endpoints")
	if body["monthlySpendCapUsd"] != float64(50) || body["resumeAtNewMonth"] != true || body["releaseStoppedAtCap"] != true {
		t.Fatalf("create body: %v", body)
	}
	eq(t, attrOf(t, st, "monthly_spend_cap_usd"), "50", "cap as configured")

	// Changed in place; the API's six-place answer does not show as a change.
	st, d = h.update(r, st, manualEndpoint(map[string]any{"name": "chat2", "monthly_spend_cap_usd": "75.5", "resume_at_new_month": false, "release_stopped_at_cap": true}))
	noErr(t, d)
	patch := lastBody(t, h.f, "PATCH", "/endpoints/"+id)
	if patch["monthlySpendCapUsd"] != 75.5 || patch["resumeAtNewMonth"] != false {
		t.Fatalf("patch: %v", patch)
	}
	if _, ok := patch["releaseStoppedAtCap"]; ok {
		t.Fatalf("unchanged release_stopped_at_cap must not be sent: %v", patch)
	}
	ep, _ := h.f.Endpoint(id)
	eq(t, *ep.MonthlySpendCapUsd, "75.500000", "cap on the API")

	// Changed outside Terraform: read shows the API's value.
	h.f.EditEndpoint(id, func(e *client.Endpoint) { s := "10.000000"; e.MonthlySpendCapUsd = &s })
	st, _, d = h.read(r, st)
	noErr(t, d)
	eq(t, attrOf(t, st, "monthly_spend_cap_usd"), "10", "drift read back")

	// Out of range is refused before anything is sent.
	_, d = h.create(r, manualEndpoint(map[string]any{"name": "chat3", "monthly_spend_cap_usd": "0.001"}))
	if !d.HasError() {
		t.Fatal("a cap under 0.01 must be refused")
	}
}

func TestAccEndpointMonthlySpendCap(t *testing.T) {
	f := tfFake(t)
	cfg := func(extra string) string {
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_endpoint" "e" {
  name        = "chat"
  plan_id     = "plan_small"
  template_id = "tpl_pytorch"
  disk_gb     = 60
  %s
}
`, extra)
	}
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg("monthly_spend_cap_usd = \"100\"\n  resume_at_new_month = true"), Check: resource.ComposeTestCheckFunc(
				saveID("apidly_endpoint.e", &id),
				resource.TestCheckResourceAttr("apidly_endpoint.e", "monthly_spend_cap_usd", "100"),
				resource.TestCheckResourceAttr("apidly_endpoint.e", "resume_at_new_month", "true"),
				resource.TestCheckResourceAttr("apidly_endpoint.e", "release_stopped_at_cap", "false"),
			)},
			{Config: cfg("monthly_spend_cap_usd = \"100\"\n  resume_at_new_month = true"), PlanOnly: true},
			{Config: cfg("monthly_spend_cap_usd = \"250.25\"\n  resume_at_new_month = true\n  release_stopped_at_cap = true"),
				ConfigPlanChecks: expectAction("apidly_endpoint.e", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					e, _ := f.Endpoint(id)
					if e.MonthlySpendCapUsd == nil || *e.MonthlySpendCapUsd != "250.250000" || !e.ReleaseStoppedAtCap {
						return fmt.Errorf("not applied: %+v", e)
					}
					return nil
				})},
			// Changed in the console: the next apply puts it back.
			{PreConfig: func() {
				f.EditEndpoint(id, func(e *client.Endpoint) { s := "5.000000"; e.MonthlySpendCapUsd = &s })
			}, Config: cfg("monthly_spend_cap_usd = \"250.25\"\n  resume_at_new_month = true\n  release_stopped_at_cap = true"),
				ConfigPlanChecks: expectAction("apidly_endpoint.e", plancheck.ResourceActionUpdate)},
			{ResourceName: "apidly_endpoint.e", ImportState: true, ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"env", "model", "hf_token_secret", "timeouts", "max_hourly_usd"}},
		},
	})
}
