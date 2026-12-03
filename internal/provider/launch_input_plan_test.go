package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A wrong image, tag, variable, label or disk size is refused at plan time (before any request) in the API's own words
// (internal/launchinput holds the rules and the shared catalogue test).
func TestSchemasRefuseWrongLaunchInputsAtPlanTime(t *testing.T) {
	h := newHarness(t)
	tpl := h.schema(NewTemplateResource())

	str := func(a schema.StringAttribute, v string) string {
		var resp validator.StringResponse
		for _, val := range a.Validators {
			val.ValidateString(h.ctx, validator.StringRequest{ConfigValue: types.StringValue(v)}, &resp)
		}
		if !resp.Diagnostics.HasError() {
			return ""
		}
		return resp.Diagnostics[0].Detail()
	}
	if got := str(tpl.Attributes["image"].(schema.StringAttribute), "my image"); got != "Image name: Spaces are not allowed." {
		t.Fatalf("image: %q", got)
	}
	if got := str(tpl.Attributes["tag"].(schema.StringAttribute), "a:b"); !strings.HasPrefix(got, "Image tag: Do not include a colon") {
		t.Fatalf("tag: %q", got)
	}
	if got := str(tpl.Attributes["args"].(schema.StringAttribute), "a\nb"); !strings.HasPrefix(got, "Launch arguments: Use one line") {
		t.Fatalf("args: %q", got)
	}

	srv := h.schema(NewServerResource())
	if got := str(srv.Attributes["label"].(schema.StringAttribute), strings.Repeat("a", 61)); got != "Label must be at most 60 characters." {
		t.Fatalf("label: %q", got)
	}
	var resp validator.Int64Response
	for _, val := range srv.Attributes["disk_gb"].(schema.Int64Attribute).Validators {
		val.ValidateInt64(h.ctx, validator.Int64Request{ConfigValue: types.Int64Value(0)}, &resp)
	}
	if !resp.Diagnostics.HasError() || resp.Diagnostics[0].Detail() != "Disk size must be at least 1." {
		t.Fatalf("disk: %v", resp.Diagnostics)
	}
	var env validator.MapResponse
	for _, val := range srv.Attributes["env"].(schema.MapAttribute).Validators {
		val.ValidateMap(h.ctx, validator.MapRequest{ConfigValue: types.MapValueMust(types.StringType, map[string]attr.Value{"1BAD": types.StringValue("x")})}, &env)
	}
	if !env.Diagnostics.HasError() || !strings.HasPrefix(env.Diagnostics[0].Detail(), "Environment variable 1BAD: Use letters") {
		t.Fatalf("env: %v", env.Diagnostics)
	}
}

// An endpoint's worker environment follows the same shared rules as a server's: a reserved name is refused at plan time.
func TestEndpointEnvUsesSharedLaunchRules(t *testing.T) {
	h := newHarness(t)
	ep := h.schema(NewEndpointResource())
	var env validator.MapResponse
	for _, val := range ep.Attributes["env"].(schema.MapAttribute).Validators {
		val.ValidateMap(h.ctx, validator.MapRequest{ConfigValue: types.MapValueMust(types.StringType, map[string]attr.Value{"PATH": types.StringValue("x")})}, &env)
	}
	if !env.Diagnostics.HasError() || !strings.Contains(env.Diagnostics[0].Detail(), "reserved") {
		t.Fatalf("env: %v", env.Diagnostics)
	}
}
