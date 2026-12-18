resource "sonarcloud_project" "example_project" {
  key        = "my-unique-project-key"
  name       = "My not-unique project name"
  visibility = "private"
}

# Imported from GitHub and bound to the repository, as the SonarCloud UI does.
resource "sonarcloud_project" "github_project" {
  key               = "my-org_my-repo"
  name              = "my-repo"
  visibility        = "private"
  github_repository = "my-org/my-repo"
}
