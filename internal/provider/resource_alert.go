package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

var (
	_ resource.Resource                   = (*alertResource)(nil)
	_ resource.ResourceWithImportState    = (*alertResource)(nil)
	_ resource.ResourceWithValidateConfig = (*alertResource)(nil)
)

// NewAlertResource is the apidly_alert factory.
func NewAlertResource() resource.Resource { return &alertResource{} }

type alertResource struct{ c *client.Client }

type alertModel struct {
	ID               types.String `tfsdk:"id"`
	Kind             types.String `tfsdk:"kind"`
	ServerID         types.String `tfsdk:"server_id"`
	ThresholdPercent types.Int64  `tfsdk:"threshold_percent"`
	Minutes          types.Int64  `tfsdk:"minutes"`
	AmountUSD        types.String `tfsdk:"amount_usd"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	Scope            types.String `tfsdk:"scope"`
	State            types.String `tfsdk:"state"`
	CreatedAt        types.String `tfsdk:"created_at"`
}

// Alerts are created and changed with the servers scope and the automation.manage permission.
var alertErr = errOpts{Scope: "servers", Resource: "apidly_alert"}

var alertMinutes = []int64{10, 15, 30, 60, 120, 240, 480, 720, 1440}

func (r *alertResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert"
}

func (r *alertResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepS := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepI := []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "An alert that notifies the owner (one email and one `alert.triggered` webhook) when a condition starts, and again only after it was back to normal. " +
			"Alerts only notify: they never stop or change a server (use the `automation` of `apidly_server` for that). At most 50 alerts per organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keepS, Description: "Alert id."},
			"kind": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description: "`gpu_idle` (GPU use under `threshold_percent` for `minutes`), `disk_full` or `gpu_memory` (at or above `threshold_percent`), " +
					"`server_stopped` (a server stopped, failed or was paused without anyone of the organization stopping it) or `spend_today` (usage charges of the UTC day reach `amount_usd`). A change replaces the alert.",
				Validators: []validator.String{stringvalidator.OneOf("gpu_idle", "disk_full", "gpu_memory", "server_stopped", "spend_today")}},
			"server_id": schema.StringAttribute{Optional: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description: "The server to watch. Leave it out to cover every server of the organization (for `spend_today`, the organization's spend). A change replaces the alert.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 64)}},
			"threshold_percent": schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: keepI,
				Description: "1 to 99. For `gpu_idle`: utilisation under this level (the API's default is 5). For `disk_full` and `gpu_memory`: at or above it (default 90). Changes in place; the alert starts afresh.",
				Validators:  []validator.Int64{int64validator.Between(1, 99)}},
			"minutes": schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: keepI,
				Description: "`gpu_idle` only: how long the GPU stays under the level (10, 15, 30, 60, 120, 240, 480, 720 or 1440; the API's default is 30). Changes in place.",
				Validators:  []validator.Int64{int64validator.OneOf(alertMinutes...)}},
			"amount_usd": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepS,
				Description: "`spend_today` only (and required for it): the day's spend in US dollars, whole cents, 1.00 to 100000.00, for example `50` or `12.50`. Changes in place.",
				Validators:  []validator.String{usdCents(100, 10_000_000)}},
			"enabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether the alert is on. Switching it off, or changing a level, starts the alert afresh. Changes in place."},
			"scope": schema.StringAttribute{Computed: true, PlanModifiers: keepS, Description: "`server` or `organization`."},
			"state": schema.StringAttribute{Computed: true,
				Description: "`triggered` while a condition is open (it was notified once), `ok` after recovery. Not a setting: it changes without any plan."},
			"created_at": schema.StringAttribute{Computed: true, PlanModifiers: keepS},
		},
	}
}

func (r *alertResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *alertResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m alertModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Kind.IsUnknown() || m.Kind.IsNull() {
		return
	}
	kind := m.Kind.ValueString()
	forbid := func(attr string, unset bool) {
		if !unset {
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Unexpected "+attr, "kind = \""+kind+"\" does not take "+attr+".")
		}
	}
	unset := func(v interface{ IsNull() bool }) bool { return v.IsNull() }
	switch kind {
	case "gpu_idle":
		forbid("amount_usd", unset(m.AmountUSD))
	case "disk_full", "gpu_memory":
		forbid("minutes", unset(m.Minutes))
		forbid("amount_usd", unset(m.AmountUSD))
	case "server_stopped":
		forbid("threshold_percent", unset(m.ThresholdPercent))
		forbid("minutes", unset(m.Minutes))
		forbid("amount_usd", unset(m.AmountUSD))
	case "spend_today":
		forbid("threshold_percent", unset(m.ThresholdPercent))
		forbid("minutes", unset(m.Minutes))
		if m.AmountUSD.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("amount_usd"), "Missing amount_usd", "kind = \"spend_today\" needs amount_usd.")
		}
	}
}

func (r *alertResource) fill(m *alertModel, a *client.Alert) {
	m.ID = types.StringValue(a.ID)
	m.Kind = types.StringValue(a.Kind)
	m.ServerID = strOrNull(a.ServerID)
	m.ThresholdPercent, m.Minutes = types.Int64Null(), types.Int64Null()
	if a.ThresholdPercent != nil {
		m.ThresholdPercent = types.Int64Value(*a.ThresholdPercent)
	}
	if a.Minutes != nil {
		m.Minutes = types.Int64Value(*a.Minutes)
	}
	m.AmountUSD = usdValue(m.AmountUSD, a.AmountUsd)
	m.Enabled = types.BoolValue(a.Enabled)
	m.Scope = types.StringValue(a.Scope)
	m.State = types.StringValue(a.State)
	m.CreatedAt = types.StringValue(a.CreatedAt)
}

// body lists the level fields that are set in the plan (only those that differ from prior when prior is not nil).
func (r *alertResource) body(plan *alertModel, prior *alertModel, diags *diag.Diagnostics) map[string]any {
	body := map[string]any{}
	if !plan.ThresholdPercent.IsNull() && !plan.ThresholdPercent.IsUnknown() && (prior == nil || !plan.ThresholdPercent.Equal(prior.ThresholdPercent)) {
		body["thresholdPercent"] = plan.ThresholdPercent.ValueInt64()
	}
	if !plan.Minutes.IsNull() && !plan.Minutes.IsUnknown() && (prior == nil || !plan.Minutes.Equal(prior.Minutes)) {
		body["minutes"] = plan.Minutes.ValueInt64()
	}
	if !plan.AmountUSD.IsNull() && !plan.AmountUSD.IsUnknown() && (prior == nil || !usdMatches(plan.AmountUSD, prior.AmountUSD.ValueString())) {
		cents, err := centsFromUSD(plan.AmountUSD.ValueString())
		if err != nil {
			diags.AddError("Invalid dollar amount", err.Error())
			return nil
		}
		body["amountCents"] = cents
	}
	if prior == nil || !plan.Enabled.Equal(prior.Enabled) {
		body["enabled"] = plan.Enabled.ValueBool()
	}
	return body
}

func (r *alertResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan alertModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := r.body(&plan, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body["kind"] = plan.Kind.ValueString()
	if !plan.ServerID.IsNull() {
		body["serverId"] = plan.ServerID.ValueString()
	}
	a, err := r.c.CreateAlert(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Creating the alert", err, alertErr)
		return
	}
	r.fill(&plan, a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state alertModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.c.GetAlert(ctx, state.ID.ValueString())
	if client.IsGone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the alert", err, alertErr)
		return
	}
	r.fill(&state, a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *alertResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan, state alertModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := r.body(&plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID, plan.CreatedAt = state.ID, state.CreatedAt
	if len(body) == 0 {
		plan.State, plan.Scope = state.State, state.Scope
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	a, err := r.c.UpdateAlert(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Changing the alert", err, alertErr)
		return
	}
	r.fill(&plan, a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state alertModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteAlert(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		addAPIError(&resp.Diagnostics, "Deleting the alert", err, alertErr)
	}
}

func (r *alertResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
