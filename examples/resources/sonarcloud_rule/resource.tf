resource "sonarcloud_rule" "unused_function" {
  key           = "go:S1144"
  markdown_note = "Remove unused functions; see the *engineering handbook*."
  tags          = ["clean-code", "team-standard"]
}
