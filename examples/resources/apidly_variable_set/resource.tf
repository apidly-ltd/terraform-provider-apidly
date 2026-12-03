variable "wandb_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

# Write-only (Terraform 1.11 and later). With `variables = { ... }` instead, the values are kept in the state.
resource "apidly_variable_set" "training" {
  name = "training"
  variables_wo = {
    WANDB_API_KEY = var.wandb_api_key
    EPOCHS        = "3"
  }
  variables_wo_version = 1
}

resource "apidly_server" "trainer" {
  label            = "trainer"
  plan_id          = data.apidly_plans.cheap_24gb.plans[0].id
  template_id      = data.apidly_template.pytorch.id
  disk_gb          = 100
  variable_set_ids = [apidly_variable_set.training.id]
}
