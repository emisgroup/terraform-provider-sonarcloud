# Project-level single-value setting
resource "sonarcloud_setting" "new_code_period" {
  component = "example_project"
  key       = "sonar.leak.period"
  value     = "previous_version"
}

# Project-level multi-value setting
resource "sonarcloud_setting" "exclusions" {
  component = "example_project"
  key       = "sonar.exclusions"
  values    = ["**/generated/**", "**/vendor/**"]
}

# Organization-level setting (requires the Enterprise plan)
resource "sonarcloud_setting" "org_exclusions" {
  key    = "sonar.global.exclusions"
  values = ["**/node_modules/**"]
}
