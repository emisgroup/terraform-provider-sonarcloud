resource "sonarcloud_organization_settings" "example" {
  description         = "Managed by Terraform"
  url                 = "https://example.com"
  new_project_private = true
}
