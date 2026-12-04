package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

var (
	_ resource.Resource                   = (*budgetResource)(nil)
	_ resource.ResourceWithImportState    = (*budgetResource)(nil)
	_ resource.ResourceWithValidateConfig = (*budgetResource)(nil)
)

// NewBudgetResource is the apidly_budget factory.
func NewBudgetResource() resource.Resource { return &budgetResource{} }

type budgetResource struct{ c *client.Client }

type budgetModel struct {
	ID               types.String `tfsdk:"id"`
	MonthlyBudgetUSD types.String `tfsdk:"monthly_budget_usd"`
	AlertThresholds  types.Set    `tfsdk:"alert_thresholds"`
	HardStop         types.Bool   `tfsdk:"hard_stop"`
	ConfirmHardStop  types.Bool   `tfsdk:"confirm_hard_stop"`
	LowBalanceUSD    types.String `tfsdk:"low_balance_usd"`
}

// The budget is changed with the full scope.
var budgetErr = errOpts{Scope: "full", Resource: "apidly_budget"}

const budgetID = "budget"

func (r *budgetResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_budget"
}

func (r *budgetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The organization's monthly budget, its alert levels and its low-balance warning. There is exactly one budget per organization, " +
			"so this resource takes it over: what the configuration leaves out is cleared (no budget, platform default for the low-balance level), " +
			"and a change made in the console shows up in the next plan. Destroying the resource clears the budget and switches the hard stop off; the alert levels stay as they are. " +
			"Needs an API key with the `full` scope. This month's spend is not part of the resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, Description: "Always `budget`."},
			"monthly_budget_usd": schema.StringAttribute{Optional: true,
				Description: "Monthly budget in US dollars, whole cents, 0.01 to 1000000.00, for example `500`. Leave it out for no budget. Changes in place.",
				Validators:  []validator.String{usdCents(1, 100_000_000)}},
			"alert_thresholds": schema.SetAttribute{Optional: true, Computed: true, ElementType: types.Int64Type,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Description:   "Percent of the budget at which a notice is sent: any of 50, 80 and 100 (the API's default is all three). Left out, the current levels stay. Changes in place.",
				Validators:    []validator.Set{setvalidator.SizeBetween(1, 3), setvalidator.ValueInt64sAre(int64validator.OneOf(50, 80, 100))}},
			"hard_stop": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Stop servers when spending reaches the budget (spending is checked every minute, so a month can end a few minutes of usage above it). Needs `monthly_budget_usd` and `confirm_hard_stop = true`. Changes in place."},
			"confirm_hard_stop": schema.BoolAttribute{Optional: true,
				Description: "Set to true to confirm that servers will be stopped when the budget is reached; the API requires this whenever `hard_stop` is turned on. Not read back."},
			"low_balance_usd": schema.StringAttribute{Optional: true,
				Description: "Balance under which the low-balance warning is sent, in US dollars, whole cents, 0.01 to 1000000.00. Leave it out for the platform's default level. Changes in place.",
				Validators:  []validator.String{usdCents(1, 100_000_000)}},
		},
	}
}

func (r *budgetResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *budgetResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m budgetModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.HardStop.IsUnknown() || !m.HardStop.ValueBool() {
		return
	}
	if m.MonthlyBudgetUSD.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("hard_stop"), "hard_stop needs a budget",
			"With no monthly_budget_usd there is nothing to compare the spend with, and the API switches the hard stop off. Set monthly_budget_usd, or hard_stop = false.")
	}
	if !m.ConfirmHardStop.IsUnknown() && !m.ConfirmHardStop.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("confirm_hard_stop"), "Confirm the hard stop",
			"hard_stop = true stops servers when the budget is reached, which interrupts running work. Set confirm_hard_stop = true to confirm that you want this.")
	}
}

func microsToUSDPtr(m *string) *string {
	if m == nil {
		return nil
	}
	n, err := client.ParseMicros(*m)
	if err != nil {
		return nil
	}
	s := client.MicrosToUSD(n)
	return &s
}

func (r *budgetResource) fill(m *budgetModel, b *client.Budget) {
	m.ID = types.StringValue(budgetID)
	m.MonthlyBudgetUSD = usdValue(m.MonthlyBudgetUSD, microsToUSDPtr(b.MonthlyBudgetMicros))
	m.LowBalanceUSD = usdValue(m.LowBalanceUSD, microsToUSDPtr(b.LowBalanceThresholdMicros))
	m.HardStop = types.BoolValue(b.HardStop)
	vals := make([]attr.Value, 0, len(b.AlertThresholds))
	for _, t := range b.AlertThresholds {
		vals = append(vals, types.Int64Value(t))
	}
	m.AlertThresholds = types.SetValueMust(types.Int64Type, vals)
}

func thresholds(ctx context.Context, s types.Set, diags *diag.Diagnostics) []int64 {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	var out []int64
	diags.Append(s.ElementsAs(ctx, &out, false)...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// body is the PUT /budget body: the whole configuration on create, only what changed on update. An amount left out
// is sent as null, which clears it.
func (r *budgetResource) body(ctx context.Context, plan, prior *budgetModel, diags *diag.Diagnostics) map[string]any {
	body := map[string]any{}
	cents := func(key string, v, old types.String) {
		if prior != nil && sameUSDConfig(v, old) {
			return
		}
		if v.IsNull() {
			body[key] = nil
			return
		}
		c, err := centsFromUSD(v.ValueString())
		if err != nil {
			diags.AddError("Invalid dollar amount", err.Error())
			return
		}
		body[key] = c
	}
	var oldBudget, oldLow types.String
	if prior != nil {
		oldBudget, oldLow = prior.MonthlyBudgetUSD, prior.LowBalanceUSD
	}
	cents("monthlyBudgetCents", plan.MonthlyBudgetUSD, oldBudget)
	cents("lowBalanceCents", plan.LowBalanceUSD, oldLow)
	if th := thresholds(ctx, plan.AlertThresholds, diags); th != nil && (prior == nil || !plan.AlertThresholds.Equal(prior.AlertThresholds)) {
		body["alertThresholds"] = th
	}
	if prior == nil || !plan.HardStop.Equal(prior.HardStop) {
		body["hardStop"] = plan.HardStop.ValueBool()
		if plan.HardStop.ValueBool() {
			body["confirmHardStop"] = true
		}
	}
	return body
}

// sameUSDConfig reports whether two dollar settings are the same: both left out, or the same amount.
func sameUSDConfig(a, b types.String) bool {
	if a.IsNull() || b.IsNull() {
		return a.IsNull() && b.IsNull()
	}
	return usdMatches(a, b.ValueString())
}

func (r *budgetResource) apply(ctx context.Context, plan, prior *budgetModel, diags *diag.Diagnostics, action string) bool {
	body := r.body(ctx, plan, prior, diags)
	if diags.HasError() {
		return false
	}
	var b *client.Budget
	var err error
	if len(body) == 0 {
		b, err = r.c.GetBudget(ctx)
	} else {
		b, err = r.c.PutBudget(ctx, body)
	}
	if err != nil {
		addAPIError(diags, action, err, budgetErr)
		return false
	}
	r.fill(plan, b)
	return true
}

func (r *budgetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan budgetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !r.apply(ctx, &plan, nil, &resp.Diagnostics, "Setting the budget") {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *budgetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var state budgetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.c.GetBudget(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the budget", err, budgetErr)
		return
	}
	r.fill(&state, b)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *budgetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	var plan, state budgetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !r.apply(ctx, &plan, &state, &resp.Diagnostics, "Changing the budget") {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete clears the budget and the low-balance level and switches the hard stop off; the alert levels are left alone.
func (r *budgetResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	if _, err := r.c.PutBudget(ctx, map[string]any{"monthlyBudgetCents": nil, "lowBalanceCents": nil, "hardStop": false}); err != nil {
		addAPIError(&resp.Diagnostics, "Clearing the budget", err, budgetErr)
	}
}

// ImportState accepts any id (there is one budget per organization) and stores `budget`.
func (r *budgetResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), budgetID)...)
}
