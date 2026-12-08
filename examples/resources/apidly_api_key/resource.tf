# A key for an AI agent that may start servers, capped at 25 US dollars a month.
resource "apidly_api_key" "agent" {
  name              = "coding-agent"
  scope             = "servers"
  monthly_limit_usd = "25"
}

# The secret is shown once, at creation; pass it on from here.
output "agent_key" {
  value     = apidly_api_key.agent.secret
  sensitive = true
}
