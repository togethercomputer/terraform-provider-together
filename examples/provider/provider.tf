terraform {
  required_providers {
    tg = {
      source = "togethercomputer/together"
      # version = "~> 0.0.1"
    }
  }
}

provider "tg" {
  # Prefer env var: TOGETHER_API_KEY
  # project_id is optional — inferred from the API key via whoami
  # (or set TOGETHER_PROJECT_ID / project_id to override)
  # api_key = var.together_api_key
}
