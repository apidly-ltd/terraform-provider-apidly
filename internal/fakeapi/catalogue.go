package fakeapi

import (
	"sort"
	"strconv"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

// GET /gpus and GET /regions as apps/web/src/lib/api/v1/gpus.ts and regions.ts build them: both are derived rows, the
// first from the plans, the second from the organization's servers. Neither route has filters.

var availabilityRank = map[string]int{"available": 2, "limited": 1, "unavailable": 0}

func (f *Fake) gpuSummaries() []any {
	by := map[string]*client.GPUModel{}
	micros := map[string]int64{}
	for _, p := range f.plans {
		priceStr := p.HourlyPriceMicros
		if v := f.PlanPrices[p.ID]; v != "" {
			priceStr = v
		}
		price, _ := strconv.ParseInt(priceStr, 10, 64)
		cur, ok := by[p.GPUModel]
		if !ok {
			by[p.GPUModel] = &client.GPUModel{GPUModel: p.GPUModel, VRAMGb: p.VRAMGb, Availability: p.Availability, GPUCounts: []int64{p.GPUCount}, Plans: 1}
			micros[p.GPUModel] = price
			continue
		}
		cur.Plans++
		if p.VRAMGb < cur.VRAMGb {
			cur.VRAMGb = p.VRAMGb
		}
		if price < micros[p.GPUModel] {
			micros[p.GPUModel] = price
		}
		if availabilityRank[p.Availability] > availabilityRank[cur.Availability] {
			cur.Availability = p.Availability
		}
		seen := false
		for _, c := range cur.GPUCounts {
			seen = seen || c == p.GPUCount
		}
		if !seen {
			cur.GPUCounts = append(cur.GPUCounts, p.GPUCount)
		}
	}
	names := make([]string, 0, len(by))
	for n := range by {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]any, 0, len(names))
	for _, n := range names {
		g := by[n]
		sort.Slice(g.GPUCounts, func(i, j int) bool { return g.GPUCounts[i] < g.GPUCounts[j] })
		g.FromHourlyPriceMicros = strconv.FormatInt(micros[n], 10)
		g.FromHourlyPriceUsd = client.MicrosToUSD(micros[n])
		out = append(out, g)
	}
	return out
}

func (f *Fake) regionSummaries() []any {
	by := map[string]*client.RegionSummary{}
	for _, s := range f.servers {
		if s.server.Status == "destroyed" || s.server.Region == nil {
			continue
		}
		key := *s.server.Region
		if s.server.RegionCode != nil {
			key = *s.server.RegionCode
		}
		if cur, ok := by[key]; ok {
			cur.Servers++
			continue
		}
		by[key] = &client.RegionSummary{Region: *s.server.Region, RegionCode: s.server.RegionCode, Continent: s.server.Continent, Servers: 1}
	}
	rows := make([]*client.RegionSummary, 0, len(by))
	for _, r := range by {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Servers != rows[j].Servers {
			return rows[i].Servers > rows[j].Servers
		}
		return rows[i].Region < rows[j].Region
	})
	out := make([]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, r)
	}
	return out
}
