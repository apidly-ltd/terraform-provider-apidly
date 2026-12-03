# A small complete setup: SSH key, a GPU server priced up front, a serverless endpoint, a budget and a webhook.
# Per-resource reference examples are in ../resources. Needs APIDLY_API_KEY in the environment.
terraform {
  required_providers {
    apidly = {
      source  = "apidly-ltd/apidly"
      version = "~> 0.1"
    }
  }
}

provider "apidly" {}

resource "apidly_ssh_key" "laptop" {
  name       = "laptop"
  public_key = file("~/.ssh/id_ed25519.pub")
}

data "apidly_plans" "cheapest_24gb" {
  min_vram_gb  = 24
  availability = "available"
  sort         = "price"
}

data "apidly_template" "pytorch" {
  id = "pytorch"
}

resource "apidly_server" "trainer" {
  label          = "trainer"
  plan_id        = data.apidly_plans.cheapest_24gb.plans[0].id
  template_id    = data.apidly_template.pytorch.id
  disk_gb        = 80
  ssh_key_ids    = [apidly_ssh_key.laptop.id]
  max_hourly_usd = "0.50"

  automation = {
    max_runtime_hours = 8
  }

  lifecycle {
    ignore_changes = [plan_id]
  }
}

resource "apidly_endpoint" "chat" {
  model                = "Qwen/Qwen2.5-7B-Instruct"
  min_workers          = 0
  max_workers          = 2
  max_hourly_spend_usd = "3"
}

resource "apidly_budget" "monthly" {
  monthly_budget_usd = "500"
  alert_thresholds   = [50, 80, 100]
}

resource "apidly_webhook" "ops" {
  url    = "https://hooks.example.com/apidly"
  events = ["server.running", "server.failed", "balance.low"]
}

output "openai_base_url" {
  value = apidly_endpoint.chat.openai_base_url
}
