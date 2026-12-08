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
	_ resource.Resource                = (*apiKeyResource)(nil)
	_ resource.ResourceWithImportState = (*apiKeyResource)(nil)
)

// NewAPIKeyResource is the apidly_api_key factory.
func NewAPIKeyResource() resource.Resource { return &apiKeyResource{} }

type apiKeyResource struct{ c *client.Client }

type apiKeyModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Scope           types.String `tfsdk:"scope"`
	MonthlyLimitUSD types.String `tfsdk:"monthly_limit_usd"`
	Secret          types.String `tfsdk:"secret"`
	Prefix          types.String `tfsdk:"prefix"`
	MonthToDateUSD  types.String `tfsdk:"month_to_date_usd"`
}

// API keys are managed with the full scope.
var apiKeyErr = errOpts{Scope: "full", Resource: "apidly_api_key"}

func (r *apiKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (r *apiKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "An API key of the organization, optionally with a monthly spending limit. At the limit, new launches, starts and volume creates made with the key are refused, " +
			"so a key handed to an AI agent cannot spend more than the limit in a month. Destroying the resource revokes the key. Needs an API key with the `full` scope.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name": schema.StringAttribute{Required: true, Description: "Name, 1 to 60 characters. Changes in place.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 60)}},
			"scope": schema.StringAttribute{Required: true, Description: "What the key may do: `read`, `servers` or `full`. Changes in place.",
				Validators: []validator.String{stringvalidator.OneOf("read", "servers", "full")}},
			"monthly_limit_usd": schema.StringAttribute{Optional: true,
				Description: "Monthly spending limit of the key in US dollars, whole cents, 0.01 to 1000000.00, for example `25`. Leave it out for no limit. Changes in place.",
				Validators:  []validator.String{usdCents(1, 100_000_000)}},
			"secret": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep,
				Description: "The key itself. The API shows it only when the key is created, so it is kept in the state; state is stored in plain text, so protect it. An imported key has no secret here."},
			"prefix": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "First characters of the key, as shown in the console."},
			"month_to_date_usd": schema.StringAttribute{Computed: true,
				Description: "What the servers and endpoints launched with this key cost this UTC month, in US dollars. Read only."},
		},
	}
}

func (r *apiKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// fill copies what the API lists. The secret is kept unless a new one is passed.
func (r *apiKeyResource) fill(m *apiKeyModel, k *client.APIKey, secret *string) {
	m.ID = types.StringValue(k.ID)
	m.Name = types.StringValue(k.Name)
	m.Scope = types.StringValue(k.Scope)
	m.Prefix = types.StringValue(k.Prefix)
	m.MonthlyLimitUSD = usdValue(m.MonthlyLimitUSD, microsToUSDPtr(k.MonthlyLimitMicros))
	if mtd := k.MonthToDateMicros; mtd != "" {
		if n, err := client.ParseMicros(mtd); err == nil {
			m.MonthToDateUSD = types.StringValue(client.MicrosToUSD(n))
		}
	}
	if m.MonthToDateUSD.IsNull() || m.MonthToDateUSD.IsUnknown() {
		m.MonthToDateUSD = types.StringValue("0.000000")
	}
	if secret != nil {
		m.Secret = types.StringValue(*secret)
	} else if m.Secret.IsUnknown() {
		m.Secret = types.StringNull()
	}
}

func limitCents(s types.String) (*int64, error) {
	if s.IsNull() || s.IsUnknown() {
		return nil, nil
	}
	c, err := centsFromUSD(s.ValueString())
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *apiKeyResource) find(ctx context.Context, id string) (*client.APIKey, error) {
	keys, err := r.c.ListAPIKeys(ctx)
	if err != nil {
		return nil, err
	}
	for i := range keys {
		if keys[i].ID == id {
			return &keys[i], nil
		}
	}
	return nil, nil
}

func (r *apiKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cents, err := limitCents(plan.MonthlyLimitUSD)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dollar amount", err.Error())
		return
	}
	k, err := r.c.CreateAPIKey(ctx, plan.Name.ValueString(), plan.Scope.ValueString(), cents)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Creating the API key", err, apiKeyErr)
		return
	}
	r.fill(&plan, &k.APIKey, &k.Key)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *apiKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	k, err := r.find(ctx, state.ID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the API key", err, apiKeyErr)
		return
	}
	if k == nil { // revoked in the console
		resp.State.RemoveResource(ctx)
		return
	}
	r.fill(&state, k, nil)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *apiKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan, state apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	var name, scope *string
	if !plan.Name.Equal(state.Name) {
		n := plan.Name.ValueString()
		name = &n
	}
	if !plan.Scope.Equal(state.Scope) {
		s := plan.Scope.ValueString()
		scope = &s
	}
	if name != nil || scope != nil {
		if err := r.c.EditAPIKey(ctx, id, name, scope); err != nil {
			addAPIError(&resp.Diagnostics, "Editing the API key", err, apiKeyErr)
			return
		}
	}
	if !sameUSDConfig(plan.MonthlyLimitUSD, state.MonthlyLimitUSD) {
		cents, err := limitCents(plan.MonthlyLimitUSD)
		if err != nil {
			resp.Diagnostics.AddError("Invalid dollar amount", err.Error())
			return
		}
		if err := r.c.SetAPIKeyLimit(ctx, id, cents); err != nil {
			addAPIError(&resp.Diagnostics, "Setting the API key's monthly limit", err, apiKeyErr)
			return
		}
	}
	k, err := r.find(ctx, id)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the API key", err, apiKeyErr)
		return
	}
	if k == nil {
		resp.Diagnostics.AddError("The API key is gone", "It was revoked while the change was applied.")
		return
	}
	plan.Secret = state.Secret
	r.fill(&plan, k, nil)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *apiKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.RevokeAPIKey(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		addAPIError(&resp.Diagnostics, "Revoking the API key", err, apiKeyErr)
	}
}

func (r *apiKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
