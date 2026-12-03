package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

// ---- apidly_gpus: GET /gpus ----
//
// The API has no filters on this route (only paging), so the data source has none either: filter with Terraform
// expressions (for example a for expression over `gpus`).

// NewGPUsDataSource is the apidly_gpus factory.
func NewGPUsDataSource() datasource.DataSource { return &gpusDataSource{} }

type gpusDataSource struct{ c *client.Client }

type gpusModel struct {
	GPUs types.List `tfsdk:"gpus"`
}

var gpuAttrTypes = map[string]attr.Type{
	"gpu_model": types.StringType, "vram_gb": types.Int64Type,
	"from_hourly_price_micros": types.StringType, "from_hourly_price_usd": types.StringType,
	"availability": types.StringType, "gpu_counts": types.ListType{ElemType: types.Int64Type}, "plans": types.Int64Type,
}

func (d *gpusDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gpus"
}

func (d *gpusDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "GPU models across the active plans: the lowest hourly price, the best availability and the GPU counts offered. " +
			"The API has no filters for this list; filter the result in the configuration.",
		Attributes: map[string]schema.Attribute{
			"gpus": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"gpu_model":                schema.StringAttribute{Computed: true},
				"vram_gb":                  schema.Int64Attribute{Computed: true, Description: "Smallest memory of one GPU among the model's plans, GB."},
				"from_hourly_price_micros": schema.StringAttribute{Computed: true, Description: "Lowest plan price per hour, millionths of a USD."},
				"from_hourly_price_usd":    schema.StringAttribute{Computed: true},
				"availability":             schema.StringAttribute{Computed: true, Description: "The best availability of any plan with this GPU: available, limited or unavailable."},
				"gpu_counts":               schema.ListAttribute{Computed: true, ElementType: types.Int64Type, Description: "GPU counts offered, ascending."},
				"plans":                    schema.Int64Attribute{Computed: true, Description: "Number of plans with this GPU."},
			}}},
		},
	}
}

func (d *gpusDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *gpusDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	list, err := d.c.ListGPUs(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Listing GPU models", err, readErr)
		return
	}
	vals := make([]attr.Value, 0, len(list))
	for _, g := range list {
		counts := make([]attr.Value, 0, len(g.GPUCounts))
		for _, n := range g.GPUCounts {
			counts = append(counts, types.Int64Value(n))
		}
		vals = append(vals, types.ObjectValueMust(gpuAttrTypes, map[string]attr.Value{
			"gpu_model": types.StringValue(g.GPUModel), "vram_gb": types.Int64Value(g.VRAMGb),
			"from_hourly_price_micros": types.StringValue(g.FromHourlyPriceMicros), "from_hourly_price_usd": strOrNullEmpty(g.FromHourlyPriceUsd),
			"availability": types.StringValue(g.Availability), "gpu_counts": types.ListValueMust(types.Int64Type, counts),
			"plans": types.Int64Value(g.Plans),
		}))
	}
	m := gpusModel{GPUs: types.ListValueMust(types.ObjectType{AttrTypes: gpuAttrTypes}, vals)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// ---- apidly_regions: GET /regions ----
//
// The regions the organization's own servers run in (plans are not pinned to a region), most servers first. No
// filters: the API route only pages.

// NewRegionsDataSource is the apidly_regions factory.
func NewRegionsDataSource() datasource.DataSource { return &regionsDataSource{} }

type regionsDataSource struct{ c *client.Client }

type regionsModel struct {
	Regions types.List `tfsdk:"regions"`
}

var regionAttrTypes = map[string]attr.Type{
	"region": types.StringType, "region_code": types.StringType, "continent": types.StringType, "servers": types.Int64Type,
}

func (d *regionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_regions"
}

func (d *regionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Regions the organization's current servers run in, with a server count. Plans are not pinned to a region: a server is " +
			"placed on the best matching machine at launch. The API has no filters for this list.",
		Attributes: map[string]schema.Attribute{
			"regions": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"region":      schema.StringAttribute{Computed: true, Description: "English country name, as on the server objects."},
				"region_code": schema.StringAttribute{Computed: true, Description: "ISO 3166-1 alpha-2 country code; null when unknown."},
				"continent":   schema.StringAttribute{Computed: true, Description: "Continent of region_code; null when unknown."},
				"servers":     schema.Int64Attribute{Computed: true},
			}}},
		},
	}
}

func (d *regionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.c = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *regionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.c == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	list, err := d.c.ListRegions(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Listing regions", err, readErr)
		return
	}
	vals := make([]attr.Value, 0, len(list))
	for _, r := range list {
		vals = append(vals, types.ObjectValueMust(regionAttrTypes, map[string]attr.Value{
			"region": types.StringValue(r.Region), "region_code": strOrNull(r.RegionCode), "continent": strOrNull(r.Continent),
			"servers": types.Int64Value(r.Servers),
		}))
	}
	m := regionsModel{Regions: types.ListValueMust(types.ObjectType{AttrTypes: regionAttrTypes}, vals)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
