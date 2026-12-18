resource "sonarcloud_quality_profile" "go" {
  name     = "Company Go way"
  language = "go"
}

resource "sonarcloud_quality_profile_project_association" "example" {
  language    = sonarcloud_quality_profile.go.language
  name        = sonarcloud_quality_profile.go.name
  project_key = "my-org_my-project"
}
