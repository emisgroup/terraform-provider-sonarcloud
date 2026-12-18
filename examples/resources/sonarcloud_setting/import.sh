# import a project-level setting using <component>,<key>
terraform import "sonarcloud_setting.exclusions" "example_project,sonar.exclusions"

# import an organization-level setting using <key>
terraform import "sonarcloud_setting.org_exclusions" "sonar.global.exclusions"
