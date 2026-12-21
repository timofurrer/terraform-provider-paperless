# Declare paperless_config once per Paperless-ngx instance. Two alternatives:

# Everything is configured with PAPERLESS_* environment variables: keep the
# database layer empty, so settings changed in the web UI show up in the plan
# and are reverted.
resource "paperless_config" "this" {}

# Or: settings stored in the database, which take precedence over the
# environment variables.
variable "llm_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "paperless_config" "custom" {
  app_title = "Family archive"

  # OCR
  language    = "deu+eng"
  output_type = "pdfa-2"
  user_args   = jsonencode({ invalidate_digital_signatures = true })

  # Archive serial numbers and tags from barcodes
  barcodes_enabled    = true
  barcode_enable_asn  = true
  barcode_enable_tag  = true
  barcode_tag_mapping = { "^TAG:(.*)$" = "\\g<1>" }

  # AI: an OpenAI-compatible LLM, embeddings from a local Ollama. The API key
  # is write-only: sent to Paperless-ngx, never stored in the state. Change
  # the version to send a new key.
  ai_enabled             = true
  llm_backend            = "openai-like"
  llm_model              = "gpt-4o-mini"
  llm_api_key_wo         = var.llm_api_key
  llm_api_key_wo_version = 1
  llm_embedding_backend  = "ollama"
  llm_embedding_model    = "nomic-embed-text"
  llm_embedding_endpoint = "http://ollama.example.com:11434"
}
