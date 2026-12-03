package provider

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

func TestConstraintsHardwareNeedsRoundTrip(t *testing.T) {
	ctx := context.Background()
	attrs := constraintsToObject(&client.Constraints{}).Attributes()
	attrs["cpu_family"] = types.StringValue("amd-epyc")
	attrs["min_disk_bandwidth_mbps"] = types.Int64Value(2000)
	attrs["min_pcie_bandwidth_gbps"] = types.Float64Value(12.5)
	attrs["static_ip"] = types.BoolValue(true)
	plan := types.ObjectValueMust(constraintsAttrTypes, attrs)

	var d diag.Diagnostics
	c := constraintsFromObject(ctx, plan, &d)
	if d.HasError() || c == nil {
		t.Fatalf("plan to client: %v", d)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	_ = json.Unmarshal(raw, &wire)
	if wire["cpuFamily"] != "amd-epyc" || wire["minDiskBandwidthMBps"] != float64(2000) ||
		wire["minPcieBandwidthGBps"] != 12.5 || wire["staticIp"] != true {
		t.Fatalf("wire body %s", raw)
	}
	var back client.Constraints
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if got := constraintsToObject(&back); !got.Equal(plan) {
		t.Fatalf("state %v != plan %v", got, plan)
	}
}

func TestConstraintsHardwareNeedsNullStayNull(t *testing.T) {
	obj := constraintsToObject(&client.Constraints{})
	var d diag.Diagnostics
	c := constraintsFromObject(context.Background(), obj, &d)
	if d.HasError() || c == nil {
		t.Fatalf("diags %v", d)
	}
	if c.CPUFamily != nil || c.MinDiskBandwidthMBps != nil || c.MinPcieBandwidthGBps != nil || c.StaticIP != nil {
		t.Fatalf("null attributes must not be sent: %+v", c)
	}
	raw, _ := json.Marshal(c)
	if string(raw) != "{}" {
		t.Fatalf("empty constraints body %s", raw)
	}
	back := constraintsToObject(c)
	for _, k := range []string{"cpu_family", "min_disk_bandwidth_mbps", "min_pcie_bandwidth_gbps", "static_ip"} {
		if !back.Attributes()[k].IsNull() {
			t.Fatalf("%s should be null, got %v", k, back.Attributes()[k])
		}
	}
}
