resource "apidly_registry" "ghcr" {
  host     = "ghcr.io"
  username = "ci-bot"
  token    = var.ghcr_token
}

# Pass the token from a secret store, not a literal.
variable "ghcr_token" {
  type      = string
  sensitive = true
}
