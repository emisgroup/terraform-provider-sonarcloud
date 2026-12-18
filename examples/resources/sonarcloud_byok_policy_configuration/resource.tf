resource "sonarcloud_byok_policy_configuration" "example" {
  enterprise_id          = "161b5629-f58d-4984-aa02-d7457587ff52"
  master_key_reference   = "arn:aws:kms:eu-west-2:123456789012:key/0f9a1c2e-3b4d-4e5f-8a6b-7c8d9e0f1a2b"
  allow_org_key_override = false
}
