resource "sonarcloud_portfolio_permission_template_role" "example" {
  permission_template_id = sonarcloud_portfolio_permission_template.example.id
  principal_type         = "group"
  principal_id           = "510c279b-c4f8-439a-97d2-dae8f783bb8c"
  role                   = "view"
}
