# Run: terraform apply -invoke action.tidbcloudext_dedicated_cluster_resume.example
action "tidbcloudext_dedicated_cluster_resume" "example" {
  config {
    cluster_id = "1234567890"
  }
}
