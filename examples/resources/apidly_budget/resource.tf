# One budget per organization: this resource takes it over.
resource "apidly_budget" "monthly" {
  monthly_budget_usd = "500"
  alert_thresholds   = [50, 80, 100]
  low_balance_usd    = "25"

  # hard_stop         = true
  # confirm_hard_stop = true # stops servers when the budget is reached
}
