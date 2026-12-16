package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

// ---- infrastructure tier (hosting) ----

// hostingAliases are the names the API used before 0.1.51-web.11. A configuration may still use them (deprecated): the
// API reads them as the tier.
var hostingAliases = map[string]string{"datacenter": "enhanced", "independent": "standard"}

// hostingTier is the tier a configured or answered hosting value names: an old name becomes its tier, any other value is
// returned unchanged.
func hostingTier(s string) string {
	if t, ok := hostingAliases[s]; ok {
		return t
	}
	return s
}

// hostingValidator accepts `enhanced` and `standard` (and `any` when allowAny), plus the deprecated old names.
type hostingValidator struct{ allowAny bool }

func (v hostingValidator) Description(context.Context) string {
	if v.allowAny {
		return "must be enhanced, standard or any"
	}
	return "must be enhanced or standard"
}
func (v hostingValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v hostingValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	switch hostingTier(req.ConfigValue.ValueString()) {
	case "enhanced", "standard":
		return
	case "any":
		if v.allowAny {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid infrastructure tier", fmt.Sprintf("%q %s.", req.ConfigValue.ValueString(), v.Description(ctx)))
}

// keepHostingAlias writes the prior hosting value back into constraints read from the API when it names the same tier,
// so a configuration that still says `datacenter` or `independent` shows no change (and replaces nothing).
func keepHostingAlias(prior types.Object, c *client.Constraints) {
	if c == nil || c.Hosting == nil || prior.IsNull() || prior.IsUnknown() {
		return
	}
	v, ok := prior.Attributes()["hosting"].(types.String)
	if !ok || v.IsNull() || v.IsUnknown() {
		return
	}
	if hostingTier(v.ValueString()) == hostingTier(*c.Hosting) {
		s := v.ValueString()
		c.Hosting = &s
	}
}
