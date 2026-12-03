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
	_ resource.Resource                = (*registryResource)(nil)
	_ resource.ResourceWithImportState = (*registryResource)(nil)
)

// NewRegistryResource is the apidly_registry factory.
func NewRegistryResource() resource.Resource { return &registryResource{} }

type registryResource struct{ c *client.Client }

type registryModel struct {
	ID        types.String `tfsdk:"id"`
	Host      types.String `tfsdk:"host"`
	Username  types.String `tfsdk:"username"`
	Token     types.String `tfsdk:"token"`
	Last4     types.String `tfsdk:"token_last4"`
	CreatedAt types.String `tfsdk:"created_at"`
}

var registryErr = errOpts{Scope: "full", Resource: "apidly_registry"}

func (r *registryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry"
}

func (r *registryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A saved container registry login, used to pull private images when a server or endpoint starts. " +
			"Needs an API key with the `full` scope. The API never returns the token, only its last four characters.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"host": schema.StringAttribute{Required: true, Description: "Registry host, for example `ghcr.io`. A change replaces the login (the API does not change a host).",
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 255)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"username": schema.StringAttribute{Required: true, Description: "User name for the registry. Changes in place.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)}},
			"token": schema.StringAttribute{Required: true, Sensitive: true,
				Description: "Access token or password. Stored in the Terraform state (the state is plain text: protect it). Changes in place. " +
					"After `terraform import` the state has no token, so the next apply sends the configured one.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)}},
			"token_last4": schema.StringAttribute{Computed: true, Description: "Last four characters of the token, as the API reports them."},
			"created_at":  schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *registryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *registryResource) fill(m *registryModel, g *client.Registry) {
	m.ID = types.StringValue(g.ID)
	m.Host = types.StringValue(g.Host)
	m.Username = types.StringValue(g.Username)
	m.Last4 = types.StringValue(g.Last4)
	m.CreatedAt = types.StringValue(g.CreatedAt)
}

func (r *registryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan registryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.c.CreateRegistry(ctx, plan.Host.ValueString(), plan.Username.ValueString(), plan.Token.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "Saving the registry login", err, registryErr)
		return
	}
	r.fill(&plan, g)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *registryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state registryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.c.FindRegistry(ctx, state.ID.ValueString())
	if err != nil {
		// A refused list (scope, feature off) never removes the login from the state.
		addAPIError(&resp.Diagnostics, "Reading the registry login", err, registryErr)
		return
	}
	if g == nil {
		resp.State.RemoveResource(ctx) // deleted outside Terraform: the next plan creates it again
		return
	}
	r.fill(&state, g)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *registryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan, state registryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{}
	if !plan.Username.Equal(state.Username) {
		body["username"] = plan.Username.ValueString()
	}
	// After an import the state has no token: send the configured one.
	if state.Token.IsNull() || !plan.Token.Equal(state.Token) {
		body["token"] = plan.Token.ValueString()
	}
	plan.ID, plan.CreatedAt, plan.Last4 = state.ID, state.CreatedAt, state.Last4
	if len(body) > 0 {
		g, err := r.c.UpdateRegistry(ctx, state.ID.ValueString(), body)
		if err != nil {
			addAPIError(&resp.Diagnostics, "Changing the registry login", err, registryErr)
			return
		}
		r.fill(&plan, g)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *registryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state registryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteRegistry(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		addAPIError(&resp.Diagnostics, "Deleting the registry login", err, registryErr)
	}
}

func (r *registryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
