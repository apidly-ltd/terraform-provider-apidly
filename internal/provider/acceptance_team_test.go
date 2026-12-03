package provider

// Acceptance tests (TF_ACC=1, real Terraform core, in-process stub) for the team resources: webhooks, secrets,
// variable sets, scheduled actions, alerts and the budget. Every Config step ends with the framework's check that the
// plan after apply is empty.

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/fakeapi"
)

func regexpMust(p string) *regexp.Regexp { return regexp.MustCompile(p) }

// ---- apidly_webhook ----

func TestAccWebhook(t *testing.T) {
	f := tfFake(t)
	cfg := func(url, events, extra string) string {
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_webhook" "ops" {
  url         = %q
  description = "ops channel"
  events      = %s
  %s
}
`, url, events, extra)
	}
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if n := f.Count("DELETE", "/webhooks/*"); n != 2 { // one in the console step, one by destroy
				return fmt.Errorf("the webhook was deleted %d times, want 2", n)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: cfg("https://example.com/hook", `["server.running", "balance.low"]`, ""),
				Check: resource.ComposeTestCheckFunc(
					saveID("apidly_webhook.ops", &id),
					resource.TestCheckResourceAttr("apidly_webhook.ops", "format", "json"),
					resource.TestCheckResourceAttr("apidly_webhook.ops", "active", "true"),
					resource.TestCheckResourceAttr("apidly_webhook.ops", "events.#", "2"),
					resource.TestCheckResourceAttrSet("apidly_webhook.ops", "secret"),
					resource.TestMatchResourceAttr("apidly_webhook.ops", "secret", regexpMust(`^whsec_`)),
				)},
			// Everything but the secret changes in place, and the secret survives an update.
			{Config: cfg("https://example.com/hook2", `["server.running", "balance.low", "alert.triggered"]`, "active = false"),
				ConfigPlanChecks: expectAction("apidly_webhook.ops", plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("apidly_webhook.ops", "active", "false"),
					resource.TestCheckResourceAttr("apidly_webhook.ops", "events.#", "3"),
					resource.TestMatchResourceAttr("apidly_webhook.ops", "secret", regexpMust(`^whsec_`)),
					fakeCheck(func() error {
						if n := f.Count("POST", "/webhooks"); n != 1 {
							return fmt.Errorf("created %d times", n)
						}
						return nil
					}),
				)},
			// The platform switched it off after failed deliveries: the plan shows it, apply switches it on.
			{PreConfig: func() { f.DisableWebhook(id) }, Config: cfg("https://example.com/hook2", `["server.running", "balance.low", "alert.triggered"]`, "active = true"),
				ConfigPlanChecks: expectAction("apidly_webhook.ops", plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr("apidly_webhook.ops", "active", "true")},
			// Deleted in the console: the next apply creates it again, with a new secret.
			{PreConfig: func() {
				if err := f.Do("DELETE", "/webhooks/"+id, ""); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg("https://example.com/hook2", `["server.running", "balance.low", "alert.triggered"]`, "active = true"),
				ConfigPlanChecks: expectAction("apidly_webhook.ops", plancheck.ResourceActionCreate), Check: saveID("apidly_webhook.ops", &id)},
			// Import: the secret cannot come back, everything else does.
			{ResourceName: "apidly_webhook.ops", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret"}},
			// A chat address is checked by the API and reported on the url attribute.
			{Config: cfg("https://example.com/not-slack", `["server.running"]`, `format = "slack"`),
				ExpectError: errRE("url_not_chat_webhook|incoming-webhook address")},
		},
	})
}

func TestAccWebhookValidation(t *testing.T) {
	f := tfFake(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerBlock(f) + `
resource "apidly_webhook" "bad" {
  url    = "https://example.com/hook"
  events = ["server.exploded"]
}
`, PlanOnly: true, ExpectError: errRE("server.exploded")},
			{Config: providerBlock(f) + `
resource "apidly_webhook" "bad" {
  url    = "https://example.com/hook"
  events = []
}
`, PlanOnly: true, ExpectError: errRE("at least 1")},
		},
	})
}

// ---- apidly_secret ----

func TestAccSecretValue(t *testing.T) {
	f := tfFake(t)
	cfg := func(value string) string {
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_secret" "hf" {
  name  = "HF_TOKEN"
  value = %q
}
`, value)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if _, ok := f.SecretValue("HF_TOKEN"); ok {
				return fmt.Errorf("the secret is still there")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: cfg("hf_first_value_1234"), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("apidly_secret.hf", "id", "HF_TOKEN"),
				resource.TestCheckResourceAttr("apidly_secret.hf", "last4", "1234"),
			)},
			// Rotation is an in-place update.
			{Config: cfg("hf_second_value_5678"), ConfigPlanChecks: expectAction("apidly_secret.hf", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					if v, _ := f.SecretValue("HF_TOKEN"); v != "hf_second_value_5678" {
						return fmt.Errorf("stored value %q", v)
					}
					return nil
				})},
			// Changed in the console: the plan wants to set it again.
			{PreConfig: func() {
				if err := f.Do("PUT", "/secrets", `{"name":"HF_TOKEN","value":"someone_elses_value_9999"}`); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg("hf_second_value_5678"), ConfigPlanChecks: expectAction("apidly_secret.hf", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					if v, _ := f.SecretValue("HF_TOKEN"); v != "hf_second_value_5678" {
						return fmt.Errorf("stored value %q", v)
					}
					return nil
				})},
			// Deleted in the console: created again.
			{PreConfig: func() {
				if err := f.Do("DELETE", "/secrets?name=HF_TOKEN", ""); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg("hf_second_value_5678"), ConfigPlanChecks: expectAction("apidly_secret.hf", plancheck.ResourceActionCreate)},
			// A new name is a new secret.
			{Config: strings.ReplaceAll(cfg("hf_second_value_5678"), "HF_TOKEN", "HF_TOKEN_2"), ConfigPlanChecks: expectAction("apidly_secret.hf", plancheck.ResourceActionReplace)},
			{ResourceName: "apidly_secret.hf", ImportState: true, ImportStateId: "HF_TOKEN_2", ImportStateVerify: true, ImportStateVerifyIgnore: []string{"value"}},
		},
	})
}

func TestAccSecretWriteOnly(t *testing.T) {
	f := tfFake(t)
	cfg := func(value string, version int) string {
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_secret" "api" {
  name             = "API_KEY"
  value_wo         = %q
  value_wo_version = %d
}
`, value, version)
	}
	noValueInState := func(s *terraform.State) error {
		for addr, r := range s.RootModule().Resources {
			for k, v := range r.Primary.Attributes {
				if strings.Contains(v, "wo_secret") {
					return fmt.Errorf("%s.%s holds the write-only value", addr, k)
				}
			}
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg("wo_secret_one_1111", 1), Check: resource.ComposeTestCheckFunc(noValueInState,
				resource.TestCheckResourceAttr("apidly_secret.api", "last4", "1111"),
				resource.TestCheckNoResourceAttr("apidly_secret.api", "value_wo"),
				fakeCheck(func() error {
					if v, _ := f.SecretValue("API_KEY"); v != "wo_secret_one_1111" {
						return fmt.Errorf("stored value %q", v)
					}
					return nil
				}))},
			// A new value with the same counter is not noticed (documented), so nothing is planned.
			{Config: cfg("wo_secret_two_2222", 1), PlanOnly: true},
			// Raising the counter sends it.
			{Config: cfg("wo_secret_two_2222", 2), ConfigPlanChecks: expectAction("apidly_secret.api", plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(noValueInState, resource.TestCheckResourceAttr("apidly_secret.api", "last4", "2222"),
					fakeCheck(func() error {
						if v, _ := f.SecretValue("API_KEY"); v != "wo_secret_two_2222" {
							return fmt.Errorf("stored value %q", v)
						}
						return nil
					}))},
			{ResourceName: "apidly_secret.api", ImportState: true, ImportStateId: "API_KEY", ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"value_wo_version"}},
		},
	})
}

func TestAccSecretConfigErrors(t *testing.T) {
	f := tfFake(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerBlock(f) + `
resource "apidly_secret" "x" {
  name = "lower_case"
  value = "v"
}
`, PlanOnly: true, ExpectError: errRE("capital letters")},
			{Config: providerBlock(f) + `
resource "apidly_secret" "x" {
  name = "OK_NAME"
}
`, PlanOnly: true, ExpectError: errRE("value_wo")},
			{Config: providerBlock(f) + `
resource "apidly_secret" "x" {
  name     = "OK_NAME"
  value    = "v"
  value_wo = "w"
  value_wo_version = 1
}
`, PlanOnly: true, ExpectError: errRE("value_wo")},
			{Config: providerBlock(f) + `
resource "apidly_secret" "x" {
  name     = "OK_NAME"
  value_wo = "w"
}
`, PlanOnly: true, ExpectError: errRE("value_wo_version")},
		},
	})
}

func TestAccSecretInUseAndFeatureOff(t *testing.T) {
	f := tfFake(t)
	cfg := providerBlock(f) + `
resource "apidly_secret" "hf" {
  name  = "HF_TOKEN"
  value = "hf_value_for_the_test"
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg},
			// The platform has the feature off: the read fails with its message and the secret stays in the state.
			{PreConfig: func() {
				f.Script(&fakeapi.Scripted{Method: "GET", Path: "/secrets", Status: 404, Code: "feature_unavailable", Message: "Secrets are switched off."})
			}, Config: cfg, PlanOnly: true, ExpectError: errRE("switched off for your account|Secrets are switched off")},
			// A secret still referenced cannot be deleted, and the error says what to do.
			{PreConfig: func() { f.SetSecretInUse("HF_TOKEN", true) }, Config: providerBlock(f), Destroy: true,
				ExpectError: errRE("still uses this secret|still references")},
			{PreConfig: func() { f.SetSecretInUse("HF_TOKEN", false) }, Config: cfg},
		},
	})
}

// ---- apidly_variable_set ----

func TestAccVariableSet(t *testing.T) {
	f := tfFake(t)
	cfg := func(name, vars string) string {
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_variable_set" "base" {
  name      = %q
  variables = %s
}
`, name, vars)
	}
	var id string
	values := func(want map[string]string) resource.TestCheckFunc {
		return fakeCheck(func() error {
			got, ok := f.VariableSetValues(id)
			if !ok {
				return fmt.Errorf("set %s is gone", id)
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				return fmt.Errorf("stored %v, want %v", got, want)
			}
			return nil
		})
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg("base", `{ HF_TOKEN = "secret:HF_TOKEN", MODE = "train" }`), Check: resource.ComposeTestCheckFunc(
				saveID("apidly_variable_set.base", &id),
				resource.TestCheckResourceAttr("apidly_variable_set.base", "variable_names.#", "2"),
				values(map[string]string{"HF_TOKEN": "secret:HF_TOKEN", "MODE": "train"}))},
			// Rename, change one value, drop one variable and add one: one in-place update.
			{Config: cfg("base-2", `{ HF_TOKEN = "secret:HF_TOKEN", MODE = "eval", SEED = "7" }`), ConfigPlanChecks: expectAction("apidly_variable_set.base", plancheck.ResourceActionUpdate),
				Check: values(map[string]string{"HF_TOKEN": "secret:HF_TOKEN", "MODE": "eval", "SEED": "7"})},
			{Config: cfg("base-2", `{ HF_TOKEN = "secret:HF_TOKEN", MODE = "eval" }`), ConfigPlanChecks: expectAction("apidly_variable_set.base", plancheck.ResourceActionUpdate),
				Check: values(map[string]string{"HF_TOKEN": "secret:HF_TOKEN", "MODE": "eval"})},
			// A variable added outside Terraform is removed again.
			{PreConfig: func() {
				if err := f.Do("PATCH", "/variable-sets/"+id, `{"variables":{"EXTRA":"x"}}`); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg("base-2", `{ HF_TOKEN = "secret:HF_TOKEN", MODE = "eval" }`), ConfigPlanChecks: expectAction("apidly_variable_set.base", plancheck.ResourceActionUpdate),
				Check: values(map[string]string{"HF_TOKEN": "secret:HF_TOKEN", "MODE": "eval"})},
			{ResourceName: "apidly_variable_set.base", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"variables"}},
			// Deleted in the console: created again.
			{PreConfig: func() {
				if err := f.Do("DELETE", "/variable-sets/"+id, ""); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg("base-2", `{ HF_TOKEN = "secret:HF_TOKEN", MODE = "eval" }`), ConfigPlanChecks: expectAction("apidly_variable_set.base", plancheck.ResourceActionCreate),
				Check: saveID("apidly_variable_set.base", &id)},
			// A name in use is reported on the name attribute.
			{PreConfig: func() {
				if err := f.Do("POST", "/variable-sets", `{"name":"taken","variables":{"A":"1"}}`); err != nil {
					t.Fatal(err)
				}
			}, Config: cfg("taken", `{ HF_TOKEN = "x" }`), ExpectError: errRE("already exists")},
		},
	})
}

func TestAccVariableSetWriteOnly(t *testing.T) {
	f := tfFake(t)
	cfg := func(vars string, version int) string {
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_variable_set" "wo" {
  name                 = "wo"
  variables_wo         = %s
  variables_wo_version = %d
}
`, vars, version)
	}
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg(`{ TOKEN = "wo-value-one" }`, 1), Check: resource.ComposeTestCheckFunc(
				saveID("apidly_variable_set.wo", &id),
				resource.TestCheckNoResourceAttr("apidly_variable_set.wo", "variables_wo"),
				resource.TestCheckResourceAttr("apidly_variable_set.wo", "variable_names.#", "1"),
				func(s *terraform.State) error {
					for k, v := range s.RootModule().Resources["apidly_variable_set.wo"].Primary.Attributes {
						if strings.Contains(v, "wo-value") {
							return fmt.Errorf("%s holds a write-only value", k)
						}
					}
					return nil
				})},
			// A changed value with the same counter is not noticed.
			{Config: cfg(`{ TOKEN = "wo-value-two" }`, 1), PlanOnly: true},
			{Config: cfg(`{ TOKEN = "wo-value-two" }`, 2), ConfigPlanChecks: expectAction("apidly_variable_set.wo", plancheck.ResourceActionUpdate),
				Check: fakeCheck(func() error {
					if got, _ := f.VariableSetValues(id); got["TOKEN"] != "wo-value-two" {
						return fmt.Errorf("stored %v", got)
					}
					return nil
				})},
			// A name added in the configuration is applied without raising the counter.
			{Config: cfg(`{ TOKEN = "wo-value-two", MORE = "m" }`, 2), ConfigPlanChecks: expectAction("apidly_variable_set.wo", plancheck.ResourceActionUpdate),
				Check: resource.TestCheckResourceAttr("apidly_variable_set.wo", "variable_names.#", "2")},
		},
	})
}

func TestAccVariableSetFeatureOff(t *testing.T) {
	f := tfFake(t)
	f.Script(&fakeapi.Scripted{Method: "POST", Path: "/variable-sets", Status: 404, Code: "feature_unavailable", Message: "Variable sets are switched off."})
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerBlock(f) + `
resource "apidly_variable_set" "x" {
  name      = "x"
  variables = { A = "1" }
}
`, ExpectError: errRE("switched off for your account")},
		},
	})
}
