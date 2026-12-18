resource "sonarcloud_permission_template" "example" {
  name = "example-template"
}

resource "sonarcloud_permission_template_user" "example" {
  template_id = sonarcloud_permission_template.example.id
  login       = "example-user@github"
  permission  = "admin"
}
