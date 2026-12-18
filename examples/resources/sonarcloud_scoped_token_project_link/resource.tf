resource "sonarcloud_scoped_token_project_link" "example" {
  scoped_token_id = sonarcloud_scoped_token.example.id
  project_id      = "510c279b-c4f8-439a-97d2-dae8f783bb8c"
}
