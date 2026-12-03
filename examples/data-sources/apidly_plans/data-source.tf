data "apidly_plans" "big" {
  min_vram_gb = 80
  sort        = "perf_per_dollar"
  limit       = 5
}

data "apidly_plans" "fast_network" {
  min_vram_gb                 = 24
  min_down_mbps               = 500
  min_up_mbps                 = 200
  min_cuda_major              = 12
  direct_ports                = true
  reliability                 = "high"
  max_interruptible_price_usd = "0.50"
  sort                        = "price"
}
