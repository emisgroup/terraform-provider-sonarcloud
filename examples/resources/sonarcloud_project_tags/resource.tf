resource "sonarcloud_project_tags" "example" {
  project_key = "my-org_my-project"
  tags        = ["backend", "go"]
}
