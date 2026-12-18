resource "sonarcloud_permission_template" "example" {
  name = "example-template"
}

resource "sonarcloud_permission_template_default" "example" {
  template_id = sonarcloud_permission_template.example.id
}
