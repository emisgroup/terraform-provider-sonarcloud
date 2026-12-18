resource "sonarcloud_quality_profile" "go" {
  name     = "Company Go way"
  language = "go"
}

resource "sonarcloud_quality_profile_default" "go" {
  language = sonarcloud_quality_profile.go.language
  name     = sonarcloud_quality_profile.go.name
}
