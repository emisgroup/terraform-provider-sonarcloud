resource "sonarcloud_project_directive" "example" {
  project_id    = "AZa1b2c3d4e5f6g7h8i9"
  type          = "REMOVE_EDGE"
  ecosystem     = "java"
  graph_type    = "namespace_graph"
  from_node_key = "com.example.core"
  to_node_key   = "com.example.legacy"
  description   = "Ignore the legacy dependency until it is removed"
}
