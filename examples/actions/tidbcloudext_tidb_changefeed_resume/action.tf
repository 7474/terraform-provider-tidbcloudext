# Run: terraform apply -invoke action.tidbcloudext_tidb_changefeed_resume.example
action "tidbcloudext_tidb_changefeed_resume" "example" {
  config {
    changefeed_id = "1234567890"
  }
}
