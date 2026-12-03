package client

// GPUModel is one row of GET /gpus: a GPU model across the active plans.
type GPUModel struct {
	GPUModel              string  `json:"gpuModel"`
	VRAMGb                int64   `json:"vramGb"`
	FromHourlyPriceMicros string  `json:"fromHourlyPriceMicros"`
	FromHourlyPriceUsd    string  `json:"fromHourlyPriceUsd"`
	Availability          string  `json:"availability"`
	GPUCounts             []int64 `json:"gpuCounts"`
	Plans                 int64   `json:"plans"`
}

// RegionSummary is one row of GET /regions: a region the organization's servers run in.
type RegionSummary struct {
	Region     string  `json:"region"`
	RegionCode *string `json:"regionCode"`
	Continent  *string `json:"continent"`
	Servers    int64   `json:"servers"`
}
