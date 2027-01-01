# Run: terraform apply -invoke action.tidbcloudext_serverless_branch_reset.example
action "tidbcloudext_serverless_branch_reset" "example" {
  config {
    cluster_id = "1234567890"
    branch_id  = "1234567890"
  }
}
