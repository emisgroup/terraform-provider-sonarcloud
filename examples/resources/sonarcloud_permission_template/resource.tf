resource "sonarcloud_permission_template" "example" {
  name                = "example-template"
  description         = "Permissions for example projects"
  project_key_pattern = "example_.*"
}
