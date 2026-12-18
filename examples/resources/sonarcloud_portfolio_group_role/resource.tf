resource "sonarcloud_portfolio_group_role" "example" {
  portfolio_id = sonarcloud_portfolio.example.id
  group_id     = "510c279b-c4f8-439a-97d2-dae8f783bb8c"
  role         = "view"
}
