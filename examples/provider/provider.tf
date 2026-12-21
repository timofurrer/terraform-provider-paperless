provider "paperless" {
  url   = "https://paperless.example.com"
  token = var.paperless_token
}

variable "paperless_token" {
  type      = string
  sensitive = true
}
