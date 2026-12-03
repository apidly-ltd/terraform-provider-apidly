variable "hf_token" {
  type      = string
  sensitive = true
  ephemeral = true # Terraform 1.10 and later: the value never reaches the plan or the state
}

# Write-only (Terraform 1.11 and later): the value is sent to the API and never stored.
# Raise value_wo_version to send a new value.
resource "apidly_secret" "hf_token" {
  name             = "HF_TOKEN"
  value_wo         = var.hf_token
  value_wo_version = 1
}

# Servers and templates refer to it as secret:HF_TOKEN in a variable value.
