package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

var (
	_ resource.Resource                     = (*secretResource)(nil)
	_ resource.ResourceWithImportState      = (*secretResource)(nil)
	_ resource.ResourceWithConfigValidators = (*secretResource)(nil)
)

// NewSecretResource is the apidly_secret factory.
func NewSecretResource() resource.Resource { return &secretResource{} }

type secretResource struct{ c *client.Client }

type secretModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Value          types.String `tfsdk:"value"`
	ValueWO        types.String `tfsdk:"value_wo"`
	ValueWOVersion types.Int64  `tfsdk:"value_wo_version"`
	Last4          types.String `tfsdk:"last4"`
	UpdatedAt      types.String `tfsdk:"updated_at"`
}

// Secrets are created and changed with the full scope.
var secretErr = errOpts{Scope: "full", Resource: "apidly_secret"}

var secretNameRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

// minDriftCheckLen is the shortest value whose last four characters are compared with the API's `last4` to notice a
// value changed outside Terraform. Shorter values are not compared: how the API shows them is not specified.
const minDriftCheckLen = 8

func (r *secretResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_secret"
}

func (r *secretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A secret of the organization. A server or template refers to it as `secret:NAME` in a variable value, and it is resolved when the " +
			"server starts. The API never returns the value, so Terraform cannot read it back. Needs an API key with the `full` scope. " +
			"Set exactly one of `value` (stored in the Terraform state) or `value_wo` (write-only: never stored in the plan or the state; needs Terraform 1.11 or later).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, Description: "Same as `name`."},
			"name": schema.StringAttribute{Required: true,
				Description:   "Capital letters, digits and underscores, starting with a letter, up to 64 characters. A change replaces the secret.",
				Validators:    []validator.String{stringvalidator.RegexMatches(secretNameRE, "must be capital letters, digits and underscores, starting with a letter (up to 64)")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"value": schema.StringAttribute{Optional: true, Sensitive: true,
				Description: "The secret value, 1 to 4096 characters. Stored in the state (state is plain text: protect it). A change rotates the value in place. " +
					"When the API's last four characters no longer match, the value was changed outside Terraform and the next plan sets it again (checked for values of 8 characters or more).",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 4096),
					// Terraform 1.11 and later: a warning that points to the write-only argument.
					stringvalidator.PreferWriteOnlyAttribute(path.MatchRoot("value_wo"))}},
			"value_wo": schema.StringAttribute{Optional: true, Sensitive: true, WriteOnly: true,
				Description: "Write-only secret value, 1 to 4096 characters: sent to the API and never stored in the plan or the state. Needs Terraform 1.11 or later. " +
					"Terraform cannot see whether it changed, so raise `value_wo_version` to rotate it. A change made outside Terraform is not detected.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 4096),
					stringvalidator.AlsoRequires(path.MatchRoot("value_wo_version"))}},
			"value_wo_version": schema.Int64Attribute{Optional: true,
				Description: "Counter for `value_wo`: change it (for example 1, then 2) to send the current `value_wo` again.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)}},
			"last4":      schema.StringAttribute{Computed: true, Description: "Last four characters of the value, as the API reports them."},
			"updated_at": schema.StringAttribute{Computed: true, Description: "When the value was last set."},
		},
	}
}

func (r *secretResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("value"), path.MatchRoot("value_wo")),
	}
}

func (r *secretResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func tail4(s string) string {
	rs := []rune(s)
	if len(rs) > 4 {
		rs = rs[len(rs)-4:]
	}
	return string(rs)
}

// fill copies the API's view of the secret named in m.
func (r *secretResource) fill(m *secretModel, s *client.Secret) {
	m.ID = m.Name
	m.Last4 = types.StringValue(s.Last4)
	m.UpdatedAt = types.StringValue(s.UpdatedAt)
}

func (r *secretResource) find(ctx context.Context, name string) (*client.Secret, error) {
	list, err := r.c.ListSecrets(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i], nil
		}
	}
	return nil, nil
}

// put sends the configured value (from value, or from the write-only value_wo that only the configuration holds).
func (r *secretResource) put(ctx context.Context, cfg tfsdk.Config, plan *secretModel, diags *diag.Diagnostics, action string) bool {
	var wo types.String
	diags.Append(cfg.GetAttribute(ctx, path.Root("value_wo"), &wo)...)
	if diags.HasError() {
		return false
	}
	value := plan.Value.ValueString()
	if !wo.IsNull() && !wo.IsUnknown() {
		value = wo.ValueString()
	}
	if value == "" {
		diags.AddError(action+" failed", "The secret value is empty or not known yet.")
		return false
	}
	if _, err := r.c.PutSecret(ctx, plan.Name.ValueString(), value); err != nil {
		addAPIError(diags, action, err, secretErr)
		return false
	}
	s, err := r.find(ctx, plan.Name.ValueString())
	if err != nil || s == nil {
		if err != nil {
			addAPIError(diags, action, err, secretErr)
		} else {
			diags.AddError(action+" failed", "The secret was saved but the API does not list it.")
		}
		return false
	}
	r.fill(plan, s)
	return true
}

func (r *secretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan secretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.put(ctx, req.Config, &plan, &resp.Diagnostics, "Saving the secret") {
		return
	}
	plan.ValueWO = types.StringNull() // write-only values are never kept
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *secretResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state secretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.find(ctx, state.Name.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the secret", err, secretErr)
		return
	}
	if s == nil {
		resp.State.RemoveResource(ctx) // deleted outside Terraform
		return
	}
	// A value kept in the state is compared with the API's last four characters; a mismatch means it was changed
	// elsewhere, so the stored value is cleared and the next plan sets it again.
	if v := state.Value.ValueString(); len([]rune(v)) >= minDriftCheckLen && tail4(v) != s.Last4 {
		state.Value = types.StringValue("")
	}
	r.fill(&state, s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *secretResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan secretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.put(ctx, req.Config, &plan, &resp.Diagnostics, "Rotating the secret") {
		return
	}
	plan.ValueWO = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *secretResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state secretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteSecret(ctx, state.Name.ValueString()); err != nil && !client.IsGone(err) {
		addAPIError(&resp.Diagnostics, "Deleting the secret", err, secretErr)
	}
}

// ImportState takes the secret's name. The value cannot be imported: the first apply after the import sets it from the
// configuration.
func (r *secretResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
