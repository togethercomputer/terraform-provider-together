data "tg_supported_model" "llama" {
  name = "meta-llama/Meta-Llama-3.1-8B-Instruct-Turbo"
}

# Convenience attrs from the first certified deployment profile:
#   data.tg_supported_model.llama.model
#   data.tg_supported_model.llama.config
