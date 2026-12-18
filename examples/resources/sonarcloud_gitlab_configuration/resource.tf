resource "sonarcloud_gitlab_configuration" "example" {
  api_url               = "https://gitlab.example.com/api/v4"
  web_url               = "https://gitlab.example.com"
  group                 = "my-group"
  personal_access_token = var.gitlab_token
}
