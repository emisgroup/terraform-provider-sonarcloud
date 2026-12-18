resource "sonarcloud_portfolio_user_role" "example" {
  portfolio_id = sonarcloud_portfolio.example.id
  user_id      = "510c279b-c4f8-439a-97d2-dae8f783bb8c"
  role         = "admin"
}
