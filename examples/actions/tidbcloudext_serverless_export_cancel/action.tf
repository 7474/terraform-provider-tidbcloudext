# Run: terraform apply -invoke action.tidbcloudext_serverless_export_cancel.example
action "tidbcloudext_serverless_export_cancel" "example" {
  config {
    cluster_id = "1234567890"
    export_id  = "1234567890"
  }
}
