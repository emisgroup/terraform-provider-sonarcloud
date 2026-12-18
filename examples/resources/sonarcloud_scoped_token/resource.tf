resource "sonarcloud_scoped_token" "example" {
  name        = "ci-scanner"
  description = "Token used by CI to scan projects"
  expires_at  = "2026-12-31T00:00:00Z"

  role_assignments = [{
    resource_type = "project"
    roles         = ["scan"]
  }]
}

output "scoped_token" {
  value     = sonarcloud_scoped_token.example.token
  sensitive = true
}
