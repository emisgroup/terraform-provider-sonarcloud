resource "sonarcloud_project_intended_architecture" "example" {
  project_id = "AZa1b2c3d4e5f6g7h8i9"
  perspectives = jsonencode([{
    qualifiers = "namespace"
    language   = "java"
    groups = [
      { label = "api", patterns = ["com.example.api.**"] },
      { label = "core", patterns = ["com.example.core.**"] },
    ]
    constraints = [{ from = "core", to = "api" }]
  }])
}
