data "apidly_budget_status" "now" {}

# Refuse to plan new servers once 80 percent of the monthly budget is spent.
check "budget_headroom" {
  assert {
    condition     = data.apidly_budget_status.now.percent < 80
    error_message = "This month's spend is at ${data.apidly_budget_status.now.percent} percent of the budget."
  }
}
