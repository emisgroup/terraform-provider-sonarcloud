resource "sonarcloud_portfolio" "example" {
  enterprise_id = "161b5629-f58d-4984-aa02-d7457587ff52"
  name          = "Payments"
  description   = "All payments services"
  selection     = "tags"
  tags          = ["payments"]
}
