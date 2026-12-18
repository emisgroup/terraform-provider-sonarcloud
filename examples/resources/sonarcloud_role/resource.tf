resource "sonarcloud_role" "example" {
  principal_id   = "510c279b-c4f8-439a-97d2-dae8f783bb8c"
  principal_type = "organizationToken"
  resource_type  = "organization"
  role           = "admin"
}
