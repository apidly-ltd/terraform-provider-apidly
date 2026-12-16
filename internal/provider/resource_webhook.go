package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

var (
	_ resource.Resource                = (*webhookResource)(nil)
	_ resource.ResourceWithImportState = (*webhookResource)(nil)
)

// NewWebhookResource is the apidly_webhook factory.
func NewWebhookResource() resource.Resource { return &webhookResource{} }

type webhookResource struct{ c *client.Client }

type webhookModel struct {
	ID             types.String `tfsdk:"id"`
	URL            types.String `tfsdk:"url"`
	Format         types.String `tfsdk:"format"`
	Description    types.String `tfsdk:"description"`
	Events         types.Set    `tfsdk:"events"`
	Active         types.Bool   `tfsdk:"active"`
	Secret         types.String `tfsdk:"secret"`
	SecretHint     types.String `tfsdk:"secret_hint"`
	DisabledReason types.String `tfsdk:"disabled_reason"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

// Webhook endpoints are read and changed with the full scope (they carry signing details).
var webhookErr = errOpts{Scope: "full", Resource: "apidly_webhook"}

// webhookEventTypes are the event types a subscription may select (OpenAPI snapshot, POST /webhooks). The two
// deprecated names are left out: the API refuses them in a new subscription.
var webhookEventTypes = []string{
	"server.requested", "server.approved", "server.rejected", "server.cancelled", "server.provisioning", "server.running",
	"server.stopped", "server.interrupted", "server.failed", "server.destroyed", "server.resumed", "server.offline",
	"server.back_online", "server.disk_low", "server.gpu_idle", "server.rental_ending", "server.rental_ended",
	"plan.available", "endpoint.created", "endpoint.paused", "endpoint.resumed", "endpoint.stopped", "endpoint.deleted",
	"endpoint.scaled", "endpoint.job.completed", "endpoint.key_limit_reached", "payment.failed", "balance.low", "balance.exhausted", "balance.topped_up",
	"invoice.created", "budget.threshold", "alert.triggered", "member.invited", "member.joined", "member.removed",
	"api_key.created", "api_key.revoked", "api_key.rotated", "api_key.updated", "transfer.completed", "transfer.failed",
	"transfer.unverified", "volume.created", "volume.deleted",
}

func (r *webhookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (r *webhookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "A webhook endpoint: Apidly sends the events you choose to a URL. Needs an API key with the `full` scope. " +
			"The API has no read of a single endpoint, so each refresh reads the list of endpoints.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "Endpoint id."},
			"url": schema.StringAttribute{Required: true, Description: "Address that receives the events (1 to 2048 characters). Changes in place. " +
				"For `slack`, `discord`, `teams` and `gchat` it must be that app's incoming-webhook address, which contains a secret token: pass it from a sensitive variable.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 2048)}},
			"format": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("json"),
				Description: "`json` (default): the signed JSON envelope. `slack`, `discord`, `teams` or `gchat`: a short chat message with no signature. Changes in place.",
				Validators:  []validator.String{stringvalidator.OneOf("json", "slack", "discord", "teams", "gchat")}},
			"description": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				Description: "Free text, up to 120 characters. Changes in place.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(120)}},
			"events": schema.SetAttribute{Required: true, ElementType: types.StringType,
				Description: "Event types to receive, 1 to 46, for example `server.running` or `balance.low`. Changes in place.",
				Validators: []validator.Set{setvalidator.SizeBetween(1, 46),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(webhookEventTypes...))}},
			"active": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether events are sent. The platform switches an endpoint off after repeated failed deliveries (see `disabled_reason`); " +
					"the next plan then shows `active` changing back to true, and applying it switches the endpoint on again. Changes in place."},
			"secret": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep,
				Description: "Signing secret of a `json` endpoint. The API shows it only when the endpoint is created, so it is kept in the state; " +
					"state is stored in plain text, so protect it. An imported endpoint has no secret here."},
			"secret_hint": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "Last characters of the signing secret."},
			"disabled_reason": schema.StringAttribute{Computed: true,
				Description: "Why the platform switched the endpoint off, or null while it is on."},
			"created_at": schema.StringAttribute{Computed: true, PlanModifiers: keep},
		},
	}
}

func (r *webhookResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// fill copies what the API returns; the secret is kept unless the answer carries one.
func (r *webhookResource) fill(m *webhookModel, w *client.Webhook) {
	m.ID = types.StringValue(w.ID)
	m.URL = types.StringValue(w.URL)
	m.Format = types.StringValue(w.Format)
	m.Description = types.StringValue(w.Description)
	m.Events = stringSet(w.Events)
	m.Active = types.BoolValue(w.Active)
	m.SecretHint = types.StringValue(w.SecretHint)
	m.DisabledReason = strOrNull(w.DisabledReason)
	m.CreatedAt = types.StringValue(w.CreatedAt)
	if w.Secret != "" {
		m.Secret = types.StringValue(w.Secret)
	} else if m.Secret.IsUnknown() {
		m.Secret = types.StringNull()
	}
}

func (r *webhookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{
		"url": plan.URL.ValueString(), "format": plan.Format.ValueString(), "description": plan.Description.ValueString(),
		"events": setStrings(ctx, plan.Events, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	w, err := r.c.CreateWebhook(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Creating the webhook", err, webhookErr)
		return
	}
	r.fill(&plan, w)
	// Save before the second step: the endpoint exists and its secret is shown only now.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if !plan.Active.ValueBool() {
		w, err = r.c.UpdateWebhook(ctx, w.ID, map[string]any{"active": false})
		if err != nil {
			addAPIError(&resp.Diagnostics, "Switching the new webhook off", err, webhookErr)
			return
		}
		r.fill(&plan, w)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *webhookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := r.c.ListWebhooks(ctx)
	if err != nil {
		// A refused list (feature off, scope) never removes the endpoint from the state.
		addAPIError(&resp.Diagnostics, "Reading the webhook", err, webhookErr)
		return
	}
	for i := range list {
		if list[i].ID == state.ID.ValueString() {
			r.fill(&state, &list[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // deleted outside Terraform: the next plan creates it again
}

func (r *webhookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan, state webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{}
	// A new url or format is checked together by the API, so both are sent when either changes.
	if !plan.URL.Equal(state.URL) || !plan.Format.Equal(state.Format) {
		body["url"], body["format"] = plan.URL.ValueString(), plan.Format.ValueString()
	}
	if !plan.Description.Equal(state.Description) {
		body["description"] = plan.Description.ValueString()
	}
	if !plan.Events.Equal(state.Events) {
		body["events"] = setStrings(ctx, plan.Events, &resp.Diagnostics)
	}
	if !plan.Active.Equal(state.Active) {
		body["active"] = plan.Active.ValueBool()
	}
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID, plan.Secret, plan.CreatedAt = state.ID, state.Secret, state.CreatedAt
	if len(body) > 0 {
		w, err := r.c.UpdateWebhook(ctx, state.ID.ValueString(), body)
		if err != nil {
			addAPIError(&resp.Diagnostics, "Changing the webhook", err, webhookErr)
			return
		}
		r.fill(&plan, w)
	} else {
		plan.SecretHint, plan.DisabledReason = state.SecretHint, state.DisabledReason
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *webhookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteWebhook(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		addAPIError(&resp.Diagnostics, "Deleting the webhook", err, webhookErr)
	}
}

func (r *webhookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
