resource "apidly_alert" "idle" {
  kind              = "gpu_idle"
  server_id         = apidly_server.notebook.id
  threshold_percent = 5
  minutes           = 60
}

resource "apidly_alert" "daily_spend" {
  kind       = "spend_today"
  amount_usd = "50"
}
