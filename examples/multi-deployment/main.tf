# Multi-deployment endpoint with for_each + relative traffic_weight.
#
# Setup:
#   export TOGETHER_API_KEY=...
#   # Optional: TOGETHER_PROJECT_ID / project_id override (else inferred via whoami)
#   # Optional local override: ~/.terraformrc dev_overrides for togethercomputer/together
#
# terraform init && terraform apply

terraform {
  required_providers {
    tg = {
      source = "togethercomputer/together"
    }
  }
}

provider "tg" {
  # Auth via TOGETHER_API_KEY (project_id inferred via whoami)
}

data "tg_supported_model" "llama" {
  name = "meta-llama/Meta-Llama-3.1-8B-Instruct-Turbo"
}

resource "tg_endpoint" "shared" {
  name       = "tf-multi-endpoint"
  visibility = "VISIBILITY_PRIVATE"
  # ip_allowlist = ["203.0.113.0/24"]
}

locals {
  # Relative weights — need not sum to 1; API normalizes. 0 = out of live split.
  deployments = {
    canary = {
      traffic_weight = 1
      min_replicas   = 1
      max_replicas   = 1
    }
    primary = {
      traffic_weight = 9
      min_replicas   = 1
      max_replicas   = 3
    }
  }
}

# Parallel for_each creates race on the endpoint etag; the provider retries 409/412.
resource "tg_endpoint_deployment" "fleet" {
  for_each = local.deployments

  endpoint_id    = tg_endpoint.shared.id
  name           = each.key # PreferConfigured base → API: canary-<suffix>, primary-<suffix>
  traffic_weight = each.value.traffic_weight

  model  = data.tg_supported_model.llama.model
  config = data.tg_supported_model.llama.config

  inactive_timeout                    = 60
  max_concurrent_requests_per_replica = "8"

  # Inline placement (XOR with profile — do not set both).
  placement = {
    inline = {
      regions    = ["us-oregon"]
      constraint = "ENFORCEMENT_PREFERRED"
    }
  }

  wait_for_ready = true
  timeouts {
    create = "90m"
  }

  autoscaling = {
    min_replicas      = each.value.min_replicas
    max_replicas      = each.value.max_replicas
    scale_up_window   = "0s"
    scale_down_window = "5m"
  }
}

# Zero-downtime model change (either instance):
#   Change model/config/placement on one tg_endpoint_deployment → provider swap:
#   new managed suffix under the same PreferConfigured base, same traffic_weight,
#   wait READY (timeouts.create), then delete old. Sibling deployments are untouched.
#   Dual full weight during cutover is OK. Failed/timed-out new is deleted; old keeps serving.
#
# Unnamed deployments (omit name) use td-<suffix> and the same swap path.

output "endpoint_id" {
  value = tg_endpoint.shared.id
}

output "deployment_ids" {
  value = { for k, d in tg_endpoint_deployment.fleet : k => d.id }
}

output "deployment_names" {
  # PreferConfigured bases as configured (not the API name-<suffix>).
  value = { for k, d in tg_endpoint_deployment.fleet : k => d.name }
}
