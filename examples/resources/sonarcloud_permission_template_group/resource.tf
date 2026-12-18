resource "sonarcloud_permission_template" "example" {
  name = "example-template"
}

resource "sonarcloud_permission_template_group" "example" {
  template_id = sonarcloud_permission_template.example.id
  group_name  = "Members"
  permission  = "codeviewer"
}
