resource "sonarcloud_quality_profile" "go" {
  name     = "Company Go way"
  language = "go"
  parent   = "Sonar way"
}
