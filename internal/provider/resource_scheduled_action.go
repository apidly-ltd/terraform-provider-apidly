package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

var (
	_ resource.Resource                   = (*scheduledActionResource)(nil)
	_ resource.ResourceWithImportState    = (*scheduledActionResource)(nil)
	_ resource.ResourceWithValidateConfig = (*scheduledActionResource)(nil)
)

// NewScheduledActionResource is the apidly_scheduled_action factory.
func NewScheduledActionResource() resource.Resource { return &scheduledActionResource{} }

type scheduledActionResource struct{ c *client.Client }

type scheduledActionModel struct {
	ID                 types.String `tfsdk:"id"`
	Action             types.String `tfsdk:"action"`
	ServerID           types.String `tfsdk:"server_id"`
	DeploymentID       types.String `tfsdk:"deployment_id"`
	Label              types.String `tfsdk:"label"`
	RunAt              types.String `tfsdk:"run_at"`
	TimeZone           types.String `tfsdk:"time_zone"`
	Status             types.String `tfsdk:"status"`
	ResultCode         types.String `tfsdk:"result_code"`
	ResultDeploymentID types.String `tfsdk:"result_deployment_id"`
	CreatedAt          types.String `tfsdk:"created_at"`
	FinishedAt         types.String `tfsdk:"finished_at"`
}

// Scheduling needs the servers scope.
var scheduledActionErr = errOpts{Scope: "servers", Resource: "apidly_scheduled_action"}

func isFinishedAction(status string) bool {
	return status == "done" || status == "failed" || status == "cancelled"
}

func (r *scheduledActionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scheduled_action"
}

func (r *scheduledActionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "One action (start, stop or destroy a server, or launch a request again) run once at a set time. " +
			"The API cannot change a scheduled action, so every setting change replaces it: the pending action is cancelled and a new one is scheduled. " +
			"Destroying the resource cancels the action while it is still pending; an action that already ran is not undone. " +
			"An action that ran, failed or was cancelled stays in the state with its `status`, and is never scheduled again by itself. " +
			"The API has no read of a single action, so each refresh reads the list (pending actions first, then the latest finished ones).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "Scheduled action id."},
			"action": schema.StringAttribute{Required: true, PlanModifiers: replace,
				Description: "`start`, `stop` or `destroy` (with `server_id`), or `launch` (with `deployment_id`). A change replaces the action.",
				Validators:  []validator.String{stringvalidator.OneOf("start", "stop", "destroy", "launch")}},
			"server_id": schema.StringAttribute{Optional: true, PlanModifiers: replace,
				Description: "The server `start`, `stop` and `destroy` act on. A change replaces the action.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 64)}},
			"deployment_id": schema.StringAttribute{Optional: true, PlanModifiers: replace,
				Description: "The server request `launch` runs again with the same settings (like `POST /deployments/{id}/launch-again`). A change replaces the action.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 64)}},
			"label": schema.StringAttribute{Optional: true, PlanModifiers: replace,
				Description: "Label of the server a `launch` creates (1 to 60 characters). A change replaces the action.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 60)}},
			"run_at": schema.StringAttribute{Required: true,
				Description: "When to run, as an RFC 3339 time with a zone, for example `2026-12-24T22:00:00Z`. The API accepts 1 minute to 90 days from now when the action is created " +
					"and runs it within about a minute of this time. The same moment written with another offset is not a change; a different moment replaces the action.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
					func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !sameInstant(req.PlanValue.ValueString(), req.StateValue.ValueString())
					}, "Replaced when the moment changes (the same moment in another offset is not a change).", "Replaced when the moment changes (the same moment in another offset is not a change).")},
				Validators: []validator.String{validRFC3339()}},
			"time_zone": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: append(append([]planmodifier.String{}, keep...), stringplanmodifier.RequiresReplace()),
				Description: "IANA zone name the console shows the time in (for example `Europe/Berlin`); it does not change when the action runs. A change replaces the action.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 64)}},
			"status": schema.StringAttribute{Computed: true, Description: "`pending`, `running`, `done`, `failed` or `cancelled`."},
			"result_code": schema.StringAttribute{Computed: true,
				Description: "Error code of a refusal or failure at run time, or `already_done`. Null while nothing went wrong."},
			"result_deployment_id": schema.StringAttribute{Computed: true, Description: "The request a `launch` created, once it ran."},
			"created_at":           schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"finished_at":          schema.StringAttribute{Computed: true, Description: "When the action finished, or null while it is pending."},
		},
	}
}

func (r *scheduledActionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *scheduledActionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m scheduledActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Action.IsUnknown() || m.Action.IsNull() {
		return
	}
	need := func(attr string, v types.String, present bool) {
		switch {
		case present && v.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Missing "+attr, "action = \""+m.Action.ValueString()+"\" needs "+attr+".")
		case !present && !v.IsNull() && !v.IsUnknown():
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Unexpected "+attr, "action = \""+m.Action.ValueString()+"\" does not take "+attr+".")
		}
	}
	launch := m.Action.ValueString() == "launch"
	need("server_id", m.ServerID, !launch)
	need("deployment_id", m.DeploymentID, launch)
	if !launch {
		need("label", m.Label, false)
	}
}

func (r *scheduledActionResource) fill(m *scheduledActionModel, a *client.ScheduledAction) {
	m.ID = types.StringValue(a.ID)
	m.Action = types.StringValue(a.Action)
	switch {
	case a.Server != nil:
		m.ServerID = types.StringValue(a.Server.ID)
	default:
		m.ServerID = types.StringNull()
	}
	switch {
	case a.Deployment != nil:
		m.DeploymentID = types.StringValue(a.Deployment.ID)
	default:
		m.DeploymentID = types.StringNull()
	}
	m.Label = strOrNull(a.Label)
	// The API answers in UTC; the configured text stays while it names the same moment.
	if m.RunAt.IsNull() || m.RunAt.IsUnknown() || !sameInstant(m.RunAt.ValueString(), a.RunAt) {
		m.RunAt = types.StringValue(a.RunAt)
	}
	m.TimeZone = strOrNull(a.TimeZone)
	m.Status = types.StringValue(a.Status)
	m.ResultCode = strOrNull(a.ResultCode)
	m.ResultDeploymentID = strOrNull(a.ResultDeploymentID)
	m.CreatedAt = types.StringValue(a.CreatedAt)
	m.FinishedAt = strOrNull(a.FinishedAt)
}

func (r *scheduledActionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan scheduledActionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{"action": plan.Action.ValueString(), "runAt": plan.RunAt.ValueString()}
	for k, v := range map[string]types.String{"serverId": plan.ServerID, "deploymentId": plan.DeploymentID, "label": plan.Label, "timeZone": plan.TimeZone} {
		if !v.IsNull() && !v.IsUnknown() {
			body[k] = v.ValueString()
		}
	}
	// One key per Create call: a retry after a dropped connection returns the first answer instead of scheduling twice.
	a, err := r.c.CreateScheduledAction(ctx, body, client.NewIdempotencyKey())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Scheduling the action", err, scheduledActionErr)
		return
	}
	r.fill(&plan, a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *scheduledActionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state scheduledActionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := r.c.ListScheduledActions(ctx, nil)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the scheduled action", err, scheduledActionErr)
		return
	}
	for i := range list {
		if list[i].ID == state.ID.ValueString() {
			r.fill(&state, &list[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	// The API lists the pending actions and only the latest finished ones, and has no delete: an action missing from
	// the list has aged out. Dropping it from the state would make the next plan schedule the same time again (which
	// is in the past by now), so the last known state is kept.
	if !isFinishedAction(state.Status.ValueString()) {
		resp.Diagnostics.AddWarning("The scheduled action is no longer listed",
			"The API no longer lists scheduled action "+state.ID.ValueString()+", which was last seen as "+state.Status.ValueString()+". "+
				"It most likely finished and dropped out of the list of recent actions. Its last known state is kept; remove it from the configuration when it is no longer needed.")
		state.Status = types.StringValue("unknown")
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update runs only when the plan differs from the state in a way that is not a change of the action: the same moment
// written with another offset. Nothing is sent; the configured text is kept.
func (r *scheduledActionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state scheduledActionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.RunAt = plan.RunAt
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *scheduledActionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state scheduledActionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if isFinishedAction(state.Status.ValueString()) || state.Status.ValueString() == "unknown" {
		return // nothing left to cancel; an action that ran is not undone
	}
	_, err := r.c.CancelScheduledAction(ctx, state.ID.ValueString())
	// 409 not_cancellable: it ran (or was cancelled) since the last read, so there is nothing to cancel.
	if err != nil && !client.IsGone(err) && !client.HasCode(err, "not_cancellable") {
		addAPIError(&resp.Diagnostics, "Cancelling the scheduled action", err, scheduledActionErr)
	}
}

func (r *scheduledActionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
