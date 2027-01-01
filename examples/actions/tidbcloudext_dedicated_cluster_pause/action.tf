# Run: terraform apply -invoke action.tidbcloudext_dedicated_cluster_pause.example
action "tidbcloudext_dedicated_cluster_pause" "example" {
  config {
    cluster_id = "1234567890"
  }
}
