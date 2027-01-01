# Run: terraform apply -invoke action.tidbcloudext_dedicated_cluster_reset_root_password.example
action "tidbcloudext_dedicated_cluster_reset_root_password" "example" {
  config {
    cluster_id    = "1234567890"
    root_password = var.root_password
  }
}

variable "root_password" {
  type      = string
  sensitive = true
}
