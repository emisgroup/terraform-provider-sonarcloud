resource "sonarcloud_project_report_subscription" "example" {
  project_key = "my-project"
  branch_key  = "main"
}
