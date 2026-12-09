terraform {
  required_providers {
    tg = {
      source = "togethercomputer/together"
    }
  }
}

provider "tg" {
  # Prefer env var: TOGETHER_API_KEY (project_id inferred via whoami)
}

data "tg_supported_model" "llama" {
  name = "meta-llama/Meta-Llama-3.1-8B-Instruct-Turbo"
}

# Endpoint name is immutable after create (plan-time reject, not RequiresReplace).
resource "tg_endpoint" "demo" {
  name       = "tf-demo-endpoint"
  visibility = "VISIBILITY_PRIVATE"
  # Bare hosts ≡ host CIDRs (203.0.113.7 ≡ 203.0.113.7/32); state keeps configured form.
  # Omit ip_allowlist to leave unrestricted; set to [] to clear.
  ip_allowlist = ["203.0.113.0/24", "203.0.113.7"]
}

resource "tg_endpoint_deployment" "primary" {
  endpoint_id    = tg_endpoint.demo.id
  name           = "primary" # PreferConfigured base → API name primary-<suffix>
  traffic_weight = 1

  model  = data.tg_supported_model.llama.model
  config = data.tg_supported_model.llama.config

  autoscaling = {
    min_replicas      = 1
    max_replicas      = 2
    scale_down_window = "5m"
  }
}

output "endpoint_id" {
  value = tg_endpoint.demo.id
}

output "endpoint_name" {
  value = tg_endpoint.demo.name
}

output "deployment_id" {
  value = tg_endpoint_deployment.primary.id
}
