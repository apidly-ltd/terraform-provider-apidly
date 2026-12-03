# Regions the organization's current servers run in.
data "apidly_regions" "in_use" {}

output "region_codes" {
  value = [for r in data.apidly_regions.in_use.regions : r.region_code if r.region_code != null]
}
