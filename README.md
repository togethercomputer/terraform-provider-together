# Together Terraform Provider

The [Together Terraform provider](https://registry.terraform.io/providers/togethercomputer/together/latest/docs) provides convenient access to
the [Together REST API](https://docs.together.ai/) from Terraform.

## Requirements

This provider requires Terraform CLI 1.0 or later. You can [install it for your system](https://developer.hashicorp.com/terraform/install)
on Hashicorp's website.

## Usage

Add the following to your `main.tf` file:

<!-- x-release-please-start-version -->

```hcl
# Declare the provider and version
terraform {
  required_providers {
    tg = {
      source  = "togethercomputer/together"
      version = "~> 0.0.1"
    }
  }
}

# Initialize the provider
provider "tg" {
  # Prefer env var: TOGETHER_API_KEY
  # project_id is optional — inferred from the API key via whoami
  api_key = "My API Key"
}

# Look up a Together-hosted model + certified deploy profile
data "tg_supported_model" "llama" {
  name = "meta-llama/Meta-Llama-3.1-8B-Instruct-Turbo"
}

# Create a dedicated endpoint
resource "tg_endpoint" "demo" {
  name = "tf-demo-endpoint"
  # Optional: visibility = "VISIBILITY_INTERNAL"  # omit = API default
}

# Deploy a model and set its relative live-traffic weight.
# Optional PreferConfigured `name` base (API gets name-<suffix>). Omit for td-<suffix> + swap.
resource "tg_endpoint_deployment" "primary" {
  endpoint_id    = tg_endpoint.demo.id
  name           = "primary" # PreferConfigured base; omit for managed td-<suffix> + swap
  traffic_weight = 1         # relative; siblings need not sum to 1 — API normalizes

  model  = data.tg_supported_model.llama.model
  config = data.tg_supported_model.llama.config # pins config revision

  # Optional: inactive_timeout = 60
  # Optional: max_concurrent_requests_per_replica = "8"
  # Optional placement — exactly one of profile or inline:
  # placement = { profile = "pp_..." }
  # placement = { inline = { regions = ["us-oregon"], constraint = "ENFORCEMENT_PREFERRED" } }
  # With name omitted: model/config/placement changes → zero-downtime swap

  autoscaling = {
    min_replicas      = 1
    max_replicas      = 2
    scale_down_window = "5m"
    # scale_up_window / scale_to_zero_window / scaling_metrics / scale_up / scale_down also supported
  }
}
```

<!-- x-release-please-end -->

Initialize your project by running `terraform init` in the directory.

Concrete examples live under [./examples](./examples): provider block, `tg_endpoint` (visibility / `ip_allowlist`), `tg_endpoint_deployment` (PreferConfigured name + managed suffix, traffic, autoscaling, placement XOR, config pin, concurrency, timeouts / `wait_for_ready`), and [multi-deployment / `for_each`](./examples/multi-deployment). Full schema docs are on the [Terraform Registry](https://registry.terraform.io/providers/togethercomputer/together/latest/docs).

### Provider Options

When you initialize the provider, the following options are supported. It is recommended to use environment variables for sensitive values like access tokens.
If an environment variable is provided, then the option does not need to be set in the terraform source.

| Property   | Environment variable  | Required | Default value |
| ---------- | --------------------- | -------- | ------------- |
| api_key    | `TOGETHER_API_KEY`    | true     | —             |
| project_id | `TOGETHER_PROJECT_ID` | false    | inferred via whoami |

Use the local name `tg` in `required_providers` and `provider "tg"`. The registry source remains `togethercomputer/together`.

### Resources / data sources

| Type | Kind | Purpose |
| ---- | ---- | ------- |
| `tg_endpoint` | resource + data source | Create or look up a dedicated endpoint (optional `visibility`) |
| `tg_endpoint_deployment` | resource | Deploy a model under an endpoint; required relative `traffic_weight` (0 ok; API normalizes) |
| `tg_model` | resource | Register a custom project model |
| `tg_supported_model` | data source | Look up a Together-hosted model + certified `model`/`config` |

Notes that match the current implementation:

- Endpoint `name` is immutable after create — renaming fails at **plan** time (no RequiresReplace/recreate). Bare vs project-qualified forms of the same name are equal.
- Deployment optional `name` is a PreferConfigured base when set (never plans Unknown/rewritten name; API uses `name-<suffix>`; model/config/placement → zero-downtime swap under the same base). Omit `name` for provider-managed `td-<suffix>` with the same swap. Import keeps the remote name verbatim until the next swap.
- There is no separate traffic-split resource; set `traffic_weight` on each `tg_endpoint_deployment`.
- `etag` is not a Terraform attribute (provider private state only).
- Destroy of a deployment: scale all targets (swap sides + primary) to `0`/`0` → parallel drain → DELETE sides before primary (bounded by `timeouts.delete`, default `45m`; 409/412 retries). No traffic-split patch — backend clears on delete.
- Destroy of an endpoint: clear traffic, wait for already-draining children; **does not** scale-to-zero foreign/shared `READY` deployments (fails with a listing instead).
- Optional `wait_for_ready` on `tg_endpoint_deployment` (default `false`): when true, Create polls until `READY` / fails on `FAILED`. Swaps always wait for ready. Bounded by `timeouts.create` (default `90m`; raise for cold image pulls).
- Deployment supports optional `placement` (profile XOR inline), `config` revision pin, `max_concurrent_requests_per_replica`, `inactive_timeout`, and autoscaling windows/metrics/scale policies.

## Semantic versioning

This package generally follows [SemVer](https://semver.org/spec/v2.0.0.html) conventions, though certain backwards-incompatible changes may be released as minor versions:

1. Changes to library internals which are technically public but not intended or documented for external use. _(Please open a GitHub issue to let us know if you are relying on such internals.)_
2. Changes that we do not expect to impact the vast majority of users in practice.

We take backwards-compatibility seriously and work hard to ensure you can rely on a smooth upgrade experience.

We are keen for your feedback; please open an [issue](https://www.github.com/togethercomputer/terraform-provider-together/issues) with questions, bugs, or suggestions.

## Contributing

See [the contributing documentation](./CONTRIBUTING.md).
