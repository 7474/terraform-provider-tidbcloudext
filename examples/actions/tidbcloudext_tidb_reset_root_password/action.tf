# Run: terraform apply -invoke action.tidbcloudext_tidb_reset_root_password.example
action "tidbcloudext_tidb_reset_root_password" "example" {
  config {
    tidb_id       = "1234567890"
    root_password = var.root_password
  }
}

variable "root_password" {
  type      = string
  sensitive = true
}
