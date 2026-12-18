resource "sonarcloud_permission_template" "example" {
  name = "example-template"
}

resource "sonarcloud_permission_template_project_creator" "example" {
  template_id = sonarcloud_permission_template.example.id
  permission  = "admin"
}
