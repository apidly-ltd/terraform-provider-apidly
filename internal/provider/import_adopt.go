package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

/*
 * Create-only inputs the API never returns (a server's env values, an endpoint's model and hf_token_secret) are null in
 * state right after `terraform import`. A plain RequiresReplace would then plan to destroy and recreate the imported
 * resource on the first apply only because the configuration names them. Instead, the import marks the resource in
 * private state, and while that mark is there a null-in-state value is adopted from the configuration in place. The
 * first update clears the mark, so from then on a change replaces the resource as before.
 */

const privateImportedKey = "imported_unadopted"

// The framework's private-state type lives in an internal package, so it is named here by its methods. A nil pointer
// of that type answers GetKey with nothing (and SetKey with an error, so clearImported only writes after a read).
type privateGetter interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type privateData interface {
	privateGetter
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func wasImported(ctx context.Context, p privateGetter) bool {
	if p == nil {
		return false
	}
	v, d := p.GetKey(ctx, privateImportedKey)
	return !d.HasError() && string(v) == "true"
}

// importByID is ImportStatePassthroughID plus the private mark described above.
func importByID(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	if resp.Private != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, privateImportedKey, []byte("true"))...)
	}
}

// clearImported removes the mark once an apply has written the adopted values to state.
func clearImported(ctx context.Context, p privateData, diags *diag.Diagnostics) {
	if wasImported(ctx, p) {
		diags.Append(p.SetKey(ctx, privateImportedKey, nil)...)
	}
}

const adoptDesc = "Replaced when the value changes, except right after an import: a value the API does not return is then adopted from the configuration in place."

func stringReplaceUnlessAdopted() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !(req.StateValue.IsNull() && wasImported(ctx, req.Private))
	}, adoptDesc, adoptDesc)
}

func mapReplaceUnlessAdopted() planmodifier.Map {
	return mapplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.MapRequest, resp *mapplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !(req.StateValue.IsNull() && wasImported(ctx, req.Private))
	}, adoptDesc, adoptDesc)
}
