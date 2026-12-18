resource "sonarcloud_project_automatic_analysis" "example" {
  project_key = "example_project"
  enabled     = true
}
