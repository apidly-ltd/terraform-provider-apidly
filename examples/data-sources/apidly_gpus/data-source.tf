data "apidly_gpus" "all" {}

# The API has no filters for this list: filter in the configuration.
output "available_gpu_models" {
  value = [for g in data.apidly_gpus.all.gpus : g.gpu_model if g.availability == "available"]
}
