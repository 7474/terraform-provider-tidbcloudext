# Run: terraform apply -invoke action.tidbcloudext_tidb_changefeed_pause.example
action "tidbcloudext_tidb_changefeed_pause" "example" {
  config {
    changefeed_id = "1234567890"
  }
}
