# Full tg_endpoint_deployment example (assumes tg_endpoint.demo + data.tg_supported_model.llama).
#
# PreferConfigured `name` base: plan/state keep "primary"; API gets primary-<suffix>.
# Omit `name` for provider-managed td-<suffix> (computed name holds the final API name).
#
# Zero-downtime model/config/placement change expectations:
#   - Provider creates a new deployment under the same base (new suffix) or a fresh td-<suffix>
#     with the same traffic_weight (dual full weight is OK briefly).
#   - Always waits for the new deployment READY (bounded by timeouts.create, default 90m),
#     then deletes the old one (scale 0/0 → drain → DELETE; backend clears traffic).
#   - On timeout/FAILED the new deployment is deleted and the old one keeps serving.
#   - wait_for_ready only gates initial Create; swaps always wait regardless.
#   - Renaming the PreferConfigured base after create is rejected at plan time.

resource "tg_endpoint_deployment" "primary" {
  endpoint_id    = tg_endpoint.demo.id
  name           = "primary"
  traffic_weight = 1

  # Pin immutable config revision from a supported-model profile (or tg_model).
  model  = data.tg_supported_model.llama.model
  config = data.tg_supported_model.llama.config

  inactive_timeout                    = 60 # minutes; 0 disables; else 30–1440
  max_concurrent_requests_per_replica = "8"

  # placement: exactly one of profile XOR inline (omit for API default).
  placement = {
    inline = {
      regions    = ["us-oregon"]
      constraint = "ENFORCEMENT_PREFERRED"
    }
  }
  # Alternate (XOR — do not set both):
  # placement = { profile = "pp_..." }

  wait_for_ready = true
  timeouts {
    create = "90m" # Create wait + swap readiness of the *new* deployment
  }

  autoscaling = {
    min_replicas         = 1
    max_replicas         = 2
    scale_up_window      = "0s"
    scale_down_window    = "5m"
    scale_to_zero_window = "30m"

    scaling_metrics = [{
      name   = "inflight_requests"
      type   = "METRIC_TARGET_TYPE_AVERAGE_VALUE"
      target = 10
    }]
  }
}
