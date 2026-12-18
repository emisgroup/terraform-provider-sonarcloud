resource "sonarcloud_quality_profile" "go" {
  name     = "Company Go way"
  language = "go"
}

resource "sonarcloud_quality_profile_rule" "cognitive_complexity" {
  profile_key = sonarcloud_quality_profile.go.key
  rule        = "go:S3776"
  severity    = "MAJOR"
  params = {
    threshold = "20"
  }
}
