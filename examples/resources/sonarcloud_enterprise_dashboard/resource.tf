resource "sonarcloud_enterprise_dashboard" "example" {
  name          = "Security overview"
  description   = "Security metrics for the portfolio"
  resource_type = "portfolio"
  resource_id   = sonarcloud_portfolio.example.id
  layout        = file("${path.module}/dashboard-layout.json")
}
