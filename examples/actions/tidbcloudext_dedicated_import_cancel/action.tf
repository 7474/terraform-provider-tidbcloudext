# Run: terraform apply -invoke action.tidbcloudext_dedicated_import_cancel.example
action "tidbcloudext_dedicated_import_cancel" "example" {
  config {
    cluster_id = "1234567890"
    import_id  = "1234567890"
  }
}
