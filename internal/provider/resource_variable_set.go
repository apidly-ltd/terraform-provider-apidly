package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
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
	_ resource.Resource                     = (*variableSetResource)(nil)
	_ resource.ResourceWithImportState      = (*variableSetResource)(nil)
	_ resource.ResourceWithConfigValidators = (*variableSetResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*variableSetResource)(nil)
)

// NewVariableSetResource is the apidly_variable_set factory.
func NewVariableSetResource() resource.Resource { return &variableSetResource{} }

type variableSetResource struct{ c *client.Client }

type variableSetModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Variables          types.Map    `tfsdk:"variables"`
	VariablesWO        types.Map    `tfsdk:"variables_wo"`
	VariablesWOVersion types.Int64  `tfsdk:"variables_wo_version"`
	VariableNames      types.Set    `tfsdk:"variable_names"`
	CreatedAt          types.String `tfsdk:"created_at"`
	UpdatedAt          types.String `tfsdk:"updated_at"`
}

// Variable sets are saved and changed with the full scope and read with the servers scope.
var variableSetErr = errOpts{Scope: "full", Resource: "apidly_variable_set"}

var (
	variableSetNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$`)
	variableNameRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

func (r *variableSetResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_variable_set"
}

func (r *variableSetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	varValidators := func() []validator.Map {
		return []validator.Map{
			mapvalidator.SizeBetween(1, 50),
			mapvalidator.KeysAre(stringvalidator.RegexMatches(variableNameRE, "must be letters, digits and underscores, not starting with a digit (up to 64)")),
			mapvalidator.ValueStringsAre(stringvalidator.LengthAtMost(4096)),
		}
	}
	resp.Schema = schema.Schema{
		Description: "A saved set of environment variables a server request attaches in one go (`variable_set_ids` of `apidly_server`). " +
			"The API never returns the values, only the names. Needs an API key with the `full` scope (the `servers` scope to read). " +
			"Set exactly one of `variables` (values stored in the Terraform state) or `variables_wo` (write-only: never stored in the plan or the state; needs Terraform 1.11 or later). " +
			"Servers already requested keep the values they were given when a set changes or is deleted.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, Description: "Variable set id."},
			"name": schema.StringAttribute{Required: true, Description: "1 to 48 letters, digits, `.`, `_` or `-`, starting with a letter or digit. Changes in place.",
				Validators: []validator.String{stringvalidator.RegexMatches(variableSetNameRE, "must be 1 to 48 letters, digits, '.', '_' or '-', starting with a letter or digit")}},
			"variables": schema.MapAttribute{Optional: true, Sensitive: true, ElementType: types.StringType,
				Validators: append(varValidators(), mapvalidator.PreferWriteOnlyAttribute(path.MatchRoot("variables_wo"))),
				Description: "Variables, 1 to 50, name to value (up to 4096 characters). Stored in the state (state is plain text: protect it). " +
					"Changes in place. A name added or removed outside Terraform shows in the plan; a changed value cannot be seen, because the API never returns values."},
			"variables_wo": schema.MapAttribute{Optional: true, Sensitive: true, WriteOnly: true, ElementType: types.StringType, Validators: varValidators(),
				Description: "Write-only variables, 1 to 50, name to value: sent to the API and never stored in the plan or the state. Needs Terraform 1.11 or later. " +
					"Terraform cannot see whether a value changed, so raise `variables_wo_version` to send all values again. Names added or removed in the configuration are applied without it."},
			"variables_wo_version": schema.Int64Attribute{Optional: true, Description: "Counter for `variables_wo`: change it (for example 1, then 2) to send the current values again.",
				Validators: []validator.Int64{int64validator.AtLeast(0)}},
			"variable_names": schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "Names of the variables the API holds."},
			"created_at":     schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"updated_at":     schema.StringAttribute{Computed: true},
		},
	}
}

func (r *variableSetResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("variables"), path.MatchRoot("variables_wo")),
		resourcevalidator.RequiredTogether(path.MatchRoot("variables_wo"), path.MatchRoot("variables_wo_version")),
	}
}

func (r *variableSetResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// ModifyPlan notices names added to or removed from the write-only variables: their values are not in the state, so
// the plan cannot see the difference unless the computed names are marked as changing.
func (r *variableSetResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var wo types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("variables_wo"), &wo)...)
	var names types.Set
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("variable_names"), &names)...)
	if resp.Diagnostics.HasError() || wo.IsNull() || wo.IsUnknown() || names.IsNull() || names.IsUnknown() {
		return
	}
	keys := make([]string, 0, len(wo.Elements()))
	for k := range wo.Elements() {
		keys = append(keys, k)
	}
	if !sameStringSet(keys, setStrings(ctx, names, &resp.Diagnostics)) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("variable_names"), types.SetUnknown(types.StringType))...)
	}
}

func (r *variableSetResource) fill(m *variableSetModel, v *client.VariableSet) {
	m.ID = types.StringValue(v.ID)
	m.Name = types.StringValue(v.Name)
	m.VariableNames = stringSet(v.VariableNames)
	m.CreatedAt = types.StringValue(v.CreatedAt)
	m.UpdatedAt = types.StringValue(v.UpdatedAt)
}

// desired returns the variables to send: the write-only ones from the configuration, else the planned ones.
func (r *variableSetResource) desired(ctx context.Context, cfg tfsdk.Config, plan *variableSetModel, diags *diag.Diagnostics) (map[string]string, bool) {
	var wo types.Map
	diags.Append(cfg.GetAttribute(ctx, path.Root("variables_wo"), &wo)...)
	if diags.HasError() {
		return nil, false
	}
	if !wo.IsNull() && !wo.IsUnknown() {
		return mapStrings(ctx, wo, diags), true
	}
	return mapStrings(ctx, plan.Variables, diags), false
}

func (r *variableSetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan variableSetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	vars, _ := r.desired(ctx, req.Config, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := r.c.CreateVariableSet(ctx, plan.Name.ValueString(), vars)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Saving the variable set", err, variableSetErr)
		return
	}
	r.fill(&plan, v)
	plan.VariablesWO = types.MapNull(types.StringType) // write-only values are never kept
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *variableSetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state variableSetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := r.c.GetVariableSet(ctx, state.ID.ValueString())
	if client.IsGone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		// 404 feature_unavailable lands here: the state is kept.
		addAPIError(&resp.Diagnostics, "Reading the variable set", err, variableSetErr)
		return
	}
	r.fill(&state, v)
	if !state.Variables.IsNull() {
		// Same rule as the env of a server: values stay as configured while the names match; a name added or removed
		// outside Terraform appears in the map so the plan shows it.
		if m, drifted := envAfterDrift(mapStrings(ctx, state.Variables, &resp.Diagnostics), v.VariableNames); drifted {
			state.Variables = mapValue(m)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *variableSetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan, state variableSetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	vars, wo := r.desired(ctx, req.Config, &plan, &resp.Diagnostics)
	old := mapStrings(ctx, state.Variables, &resp.Diagnostics)
	names := setStrings(ctx, state.VariableNames, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{}
	if !plan.Name.Equal(state.Name) {
		body["name"] = plan.Name.ValueString()
	}
	changed := map[string]any{}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	// Write-only values are sent again only when the counter changed or names were added or removed.
	resend := !wo || !plan.VariablesWOVersion.Equal(state.VariablesWOVersion) || !sameStringSet(keys, names)
	for k, v := range vars {
		if !resend {
			break
		}
		// Only a changed value is sent, unless the values are write-only (nothing to compare with) or the sent ones are not known.
		if prev, known := old[k]; wo || !known || prev != v {
			changed[k] = v
		}
	}
	for _, n := range names {
		if _, keep := vars[n]; !keep && resend {
			changed[n] = nil // removes the variable
		}
	}
	if len(changed) > 0 {
		body["variables"] = changed
	}
	plan.ID, plan.CreatedAt = state.ID, state.CreatedAt
	if len(body) == 0 {
		plan.VariableNames, plan.UpdatedAt = state.VariableNames, state.UpdatedAt
		plan.VariablesWO = types.MapNull(types.StringType)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	v, err := r.c.UpdateVariableSet(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Changing the variable set", err, variableSetErr)
		return
	}
	r.fill(&plan, v)
	plan.VariablesWO = types.MapNull(types.StringType)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *variableSetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state variableSetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteVariableSet(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		addAPIError(&resp.Diagnostics, "Deleting the variable set", err, variableSetErr)
	}
}

func (r *variableSetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
