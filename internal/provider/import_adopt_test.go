package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
	"github.com/apidly-ltd/terraform-provider-apidly/internal/fakeapi"
)

// An imported resource whose configuration names create-only inputs the API never returns (an endpoint's model and
// hf_token_secret, a server's env values) is adopted in place on the first apply, never destroyed and recreated.
// After that apply, a real change to such an input replaces the resource as before.

func outsideClient(t *testing.T, f *fakeapi.Fake) *client.Client {
	t.Helper()
	c, err := client.New(client.Options{BaseURL: f.URL(), APIKey: fakeapi.Token})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAccEndpointImportAdoptsModel(t *testing.T) {
	f := tfFake(t)
	// Made outside Terraform (console or CLI), then imported with an import block.
	e, err := outsideClient(t, f).CreateEndpoint(context.Background(),
		map[string]any{"model": "Qwen/Qwen2.5-7B-Instruct", "maxWorkers": 2}, client.NewIdempotencyKey())
	if err != nil {
		t.Fatal(err)
	}
	cfg := func(model string, importBlock bool) string {
		s := providerBlock(f) + `
resource "apidly_endpoint" "m" {
  model       = "` + model + `"
  max_workers = 2
}
`
		if importBlock {
			s += "import {\n  to = apidly_endpoint.m\n  id = \"" + e.ID + "\"\n}\n"
		}
		return s
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg("Qwen/Qwen2.5-7B-Instruct", true), ConfigPlanChecks: expectAction("apidly_endpoint.m", plancheck.ResourceActionUpdate),
				Check: resource.TestCheckResourceAttr("apidly_endpoint.m", "model", "Qwen/Qwen2.5-7B-Instruct")},
			{Config: cfg("Qwen/Qwen2.5-7B-Instruct", false), PlanOnly: true},
			// Once adopted, another model replaces the endpoint.
			{Config: cfg("Qwen/Qwen2.5-3B-Instruct", false), ConfigPlanChecks: expectAction("apidly_endpoint.m", plancheck.ResourceActionReplace)},
		},
	})
}

func TestAccServerImportAdoptsEnv(t *testing.T) {
	f := tfFake(t)
	out, _, err := outsideClient(t, f).CreateServer(context.Background(), client.CreateServerRequest{
		PlanID: "plan_small", TemplateID: "tpl_ubuntu", Label: "adopt", DiskGb: 20, Env: map[string]string{"MODE": "a"},
	}, client.NewIdempotencyKey())
	if err != nil || out.Server == nil {
		t.Fatalf("create: %v", err)
	}
	cfg := func(value string, importBlock bool) string {
		s := providerBlock(f) + `
resource "apidly_server" "s" {
  label       = "adopt"
  plan_id     = "plan_small"
  template_id = "tpl_ubuntu"
  disk_gb     = 20
  env = {
    MODE = "` + value + `"
  }
}
`
		if importBlock {
			s += "import {\n  to = apidly_server.s\n  id = \"" + out.Server.ID + "\"\n}\n"
		}
		return s
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy:             noServersLeft(f),
		Steps: []resource.TestStep{
			{Config: cfg("a", true), ConfigPlanChecks: expectAction("apidly_server.s", plancheck.ResourceActionUpdate),
				Check: resource.TestCheckResourceAttr("apidly_server.s", "env.MODE", "a")},
			{Config: cfg("a", false), PlanOnly: true},
			{Config: cfg("b", false), ConfigPlanChecks: expectAction("apidly_server.s", plancheck.ResourceActionReplace)},
		},
	})
}
