data "sonarcloud_project_branch" "main" {
  project_key = "my_project"
}

resource "sonarcloud_portfolio" "example" {
  name               = "My portfolio"
  selection          = "projects"
  project_branch_ids = [data.sonarcloud_project_branch.main.id]
}
