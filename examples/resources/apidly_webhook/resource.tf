resource "apidly_webhook" "ops" {
  url         = "https://hooks.example.com/apidly"
  description = "Server and balance events"
  events      = ["server.running", "server.failed", "balance.low"]
}

# The signing secret is shown by the API only when the endpoint is created. It is kept in the
# (sensitive) state so a receiver can be configured from it.
output "webhook_signing_secret" {
  value     = apidly_webhook.ops.secret
  sensitive = true
}
