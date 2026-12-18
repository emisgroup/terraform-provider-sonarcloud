resource "sonarcloud_github_configuration" "example" {
  dop_flavor      = "GITHUB_GHES"
  api_url         = "https://github.example.com/api/v3"
  web_url         = "https://github.example.com"
  tenant_slug     = "example"
  application_id  = "123456"
  installation_id = "7654321"
  private_key     = var.github_private_key
  webhook_secret  = var.github_webhook_secret
}
