package provider

// The template's inference block and latest_cuda_tag.

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

func TestTemplateInferenceAndLatestCudaTag(t *testing.T) {
	h := newHarness(t)
	r := NewTemplateResource()

	// Left out: nothing sent, defaults read back.
	st, d := h.create(r, ownTemplateConfig(nil))
	noErr(t, d)
	body := lastBody(t, h.f, "POST", "/templates")
	for _, k := range []string{"inference", "latestCudaTag"} {
		if _, sent := body[k]; sent {
			t.Fatalf("%s left out must not be sent: %v", k, body)
		}
	}
	eq(t, attrOf(t, st, "inference"), nil, "no inference")
	eq(t, attrOf(t, st, "latest_cuda_tag"), false, "default false")

	cfg := ownTemplateConfig(map[string]any{"name": "serve", "image": "pytorch/pytorch", "latest_cuda_tag": true,
		"inference": map[string]any{"api": "openai", "health_path": "/health", "port": 8000}})
	st, d = h.create(r, cfg)
	noErr(t, d)
	id := attrOf(t, st, "id").(string)
	body = lastBody(t, h.f, "POST", "/templates")
	eq(t, body["latestCudaTag"], true, "latestCudaTag sent")
	eq(t, body["inference"], map[string]any{"api": "openai", "healthPath": "/health", "port": float64(8000)}, "inference sent")

	// Changed in place.
	cfg["inference"] = map[string]any{"api": "http", "health_path": "/ready", "port": 9000}
	cfg["latest_cuda_tag"] = false
	st, d = h.update(r, st, cfg)
	noErr(t, d)
	patch := lastBody(t, h.f, "PATCH", "/templates/"+id)
	eq(t, patch["inference"], map[string]any{"api": "http", "healthPath": "/ready", "port": float64(9000)}, "inference patched")
	eq(t, patch["latestCudaTag"], false, "latestCudaTag patched")

	// Removing the block sends null.
	delete(cfg, "inference")
	st, d = h.update(r, st, cfg)
	noErr(t, d)
	patch = lastBody(t, h.f, "PATCH", "/templates/"+id)
	if v, sent := patch["inference"]; !sent || v != nil {
		t.Fatalf("removed inference must be sent as null: %v", patch)
	}
	eq(t, attrOf(t, st, "inference"), nil, "inference removed")

	// The API refuses latest_cuda_tag for another image.
	_, d = h.create(r, ownTemplateConfig(map[string]any{"name": "x", "latest_cuda_tag": true}))
	if !d.HasError() {
		t.Fatal("latest_cuda_tag on a non-CUDA image must surface the API's refusal")
	}
}

func TestAccTemplateInference(t *testing.T) {
	f := tfFake(t)
	cfg := func(extra string) string {
		return providerBlock(f) + fmt.Sprintf(`
resource "apidly_template" "t" {
  name        = "serve"
  image       = "pytorch/pytorch"
  launch_mode = "app"
  %s
}
`, extra)
	}
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg(`latest_cuda_tag = true
  inference = { api = "openai", health_path = "/health", port = 8000 }`), Check: resource.ComposeTestCheckFunc(
				saveID("apidly_template.t", &id),
				resource.TestCheckResourceAttr("apidly_template.t", "inference.api", "openai"),
				resource.TestCheckResourceAttr("apidly_template.t", "inference.port", "8000"),
				resource.TestCheckResourceAttr("apidly_template.t", "latest_cuda_tag", "true"),
			)},
			{Config: cfg(`latest_cuda_tag = true
  inference = { api = "openai", health_path = "/health", port = 8000 }`), PlanOnly: true},
			{Config: cfg(`inference = { api = "http", health_path = "/ready", port = 9000 }`),
				ConfigPlanChecks: expectAction("apidly_template.t", plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("apidly_template.t", "inference.health_path", "/ready"),
					resource.TestCheckResourceAttr("apidly_template.t", "latest_cuda_tag", "false"),
				)},
			// Changed in the console: the next apply puts it back.
			{PreConfig: func() {
				f.EditTemplate(id, func(tp *client.Template) { tp.Inference = nil })
			}, Config: cfg(`inference = { api = "http", health_path = "/ready", port = 9000 }`),
				ConfigPlanChecks: expectAction("apidly_template.t", plancheck.ResourceActionUpdate)},
			{Config: cfg(``), ConfigPlanChecks: expectAction("apidly_template.t", plancheck.ResourceActionUpdate),
				Check: resource.TestCheckNoResourceAttr("apidly_template.t", "inference")},
			{ResourceName: "apidly_template.t", ImportState: true, ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"secret_env", "revision"}},
		},
	})
}
