resource "tg_model" "custom" {
  name          = "my-custom-model"
  base_model_id = "mdl_..." # supported base model id
  type          = "model"   # or "adapter"
  # description = "Fine-tuned for ..."
}
