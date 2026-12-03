package provider

import (
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// listOf returns the objects of a list attribute of a data source state.
func listOf(t *testing.T, raw tftypes.Value, name string) []map[string]tftypes.Value {
	t.Helper()
	var m map[string]tftypes.Value
	if err := raw.As(&m); err != nil {
		t.Fatal(err)
	}
	var list []tftypes.Value
	if err := m[name].As(&list); err != nil {
		t.Fatal(err)
	}
	out := []map[string]tftypes.Value{}
	for _, v := range list {
		var o map[string]tftypes.Value
		if err := v.As(&o); err != nil {
			t.Fatal(err)
		}
		out = append(out, o)
	}
	return out
}

func TestGPUsDataSource(t *testing.T) {
	h := newHarness(t)
	h.f.PageSize = 1 // the list goes over several pages
	st, d := h.readData(NewGPUsDataSource(), nil)
	noErr(t, d)
	rows := listOf(t, st.Raw, "gpus")
	if len(rows) != 3 {
		t.Fatalf("want 3 GPU models, got %d", len(rows))
	}
	str := func(o map[string]tftypes.Value, k string) string {
		var s string
		_ = o[k].As(&s)
		return s
	}
	// Ordered by model name.
	eq(t, str(rows[0], "gpu_model"), "Test GPU 24", "first model")
	eq(t, str(rows[0], "from_hourly_price_micros"), "300000", "micros")
	eq(t, str(rows[0], "from_hourly_price_usd"), "0.300000", "usd")
	eq(t, str(rows[0], "availability"), "available", "availability")
	eq(t, str(rows[2], "gpu_model"), "Test GPU 80", "last model")
	eq(t, str(rows[2], "availability"), "limited", "limited")
	var counts []tftypes.Value
	_ = rows[0]["gpu_counts"].As(&counts)
	eq(t, len(counts), 1, "gpu counts")
	if h.f.Count("GET", "/gpus") < 3 {
		t.Fatalf("expected one request per page, got %d", h.f.Count("GET", "/gpus"))
	}
}

func TestRegionsDataSource(t *testing.T) {
	h := newHarness(t)
	st, d := h.readData(NewRegionsDataSource(), nil)
	noErr(t, d)
	eq(t, len(listOf(t, st.Raw, "regions")), 0, "no servers, no regions")

	_, d = h.create(NewServerResource(), baseServer(nil))
	noErr(t, d)
	_, d = h.create(NewServerResource(), baseServer(nil))
	noErr(t, d)
	st, d = h.readData(NewRegionsDataSource(), nil)
	noErr(t, d)
	rows := listOf(t, st.Raw, "regions")
	eq(t, len(rows), 1, "one region")
	var region, code string
	_ = rows[0]["region"].As(&region)
	_ = rows[0]["region_code"].As(&code)
	bf := new(big.Float)
	_ = rows[0]["servers"].As(&bf)
	servers, _ := bf.Int64()
	eq(t, region, "Testland", "region")
	eq(t, code, "TL", "code")
	eq(t, servers, int64(2), "server count")
}
