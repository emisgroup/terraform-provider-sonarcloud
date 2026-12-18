resource "sonarcloud_ip_allowlist" "example" {
  enterprise_id = "161b5629-f58d-4984-aa02-d7457587ff52"
  ip_ranges     = ["203.0.113.0/24", "198.51.100.10"]
}
