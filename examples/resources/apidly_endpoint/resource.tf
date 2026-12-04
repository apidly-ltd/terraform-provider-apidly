# From a model: the platform chooses template, plan, disk, variables and port. Settings the one-call create does not
# take (here max_hourly_spend_usd, auto_rollback, rate_limit_per_minute and the monthly cap) are applied right after it, in the same apply.
resource "apidly_endpoint" "chat" {
  model                = "Qwen/Qwen2.5-7B-Instruct"
  min_workers          = 0
  max_workers          = 2
  max_hourly_spend_usd = "3"

  # Roll a failing rolling update back by itself instead of pausing it.
  auto_rollback = true
  # The endpoint's own proxy limit per minute, all keys together (1-1200; left out = the platform limit of 1200).
  rate_limit_per_minute = 300

  # Monthly cap, checked every minute: at it the endpoint pauses itself and releases its workers.
  monthly_spend_cap_usd = "200"
  # Resume by itself when a new month starts below the cap (default: stay paused).
  resume_at_new_month = true
  # Also release stopped workers (their disks keep billing) at the cap.
  release_stopped_at_cap = true
}

output "openai_base_url" {
  value = apidly_endpoint.chat.openai_base_url
}
