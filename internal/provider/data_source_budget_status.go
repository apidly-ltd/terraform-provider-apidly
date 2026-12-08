package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

// NewBudgetStatusDataSource is the apidly_budget_status factory.
func NewBudgetStatusDataSource() datasource.DataSource { return &budgetStatusDataSource{} }

type budgetStatusDataSource struct{ c *client.Client }

type budgetStatusModel struct {
	ID        types.String  `tfsdk:"id"`
	Month     types.String  `tfsdk:"month"`
	Level     types.String  `tfsdk:"level"`
	Percent   types.Float64 `tfsdk:"percent"`
	HardStop  types.Bool    `tfsdk:"hard_stop"`
	SpentUSD  types.String  `tfsdk:"spent_usd"`
	BudgetUSD types.String  `tfsdk:"budget_usd"`
}

func (d *budgetStatusDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_budget_status"
}

func (d *budgetStatusDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This month's spend against the organization's monthly budget (see `apidly_budget`), read when the plan is made. " +
			"Use it in a `check` block or a `precondition` to stop an apply when the budget is nearly used.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, Description: "The UTC month, `YYYY-MM`."},
			"month":      schema.StringAttribute{Computed: true, Description: "The UTC month the figures are for, `YYYY-MM`."},
			"level":      schema.StringAttribute{Computed: true, Description: "`none` (no budget set), `ok`, `warn`, `critical` or `reached`."},
			"percent":    schema.Float64Attribute{Computed: true, Description: "Percent of the budget spent so far (0 when there is no budget)."},
			"hard_stop":  schema.BoolAttribute{Computed: true, Description: "Whether servers are stopped when the budget is reached."},
			"spent_usd":  schema.StringAttribute{Computed: true, Description: "Spent this month, in US dollars with six places."},
			"budget_usd": schema.StringAttribute{Computed: true, Description: "The monthly budget in US dollars with six places; null when there is none."},
		},
	}
}

func (d *budgetStatusDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *budgetStatusDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	st, err := d.c.GetBudgetStatus(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the budget status", err, readErr)
		return
	}
	m := budgetStatusModel{ID: types.StringValue(st.Month), Month: types.StringValue(st.Month), Level: types.StringValue(st.Level),
		Percent: types.Float64Value(st.Percent), HardStop: types.BoolValue(st.HardStop), BudgetUSD: types.StringNull()}
	if n, err := client.ParseMicros(st.SpentMicros); err == nil {
		m.SpentUSD = types.StringValue(client.MicrosToUSD(n))
	}
	m.BudgetUSD = types.StringPointerValue(microsToUSDPtr(st.BudgetMicros))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
