# Run: terraform apply -invoke action.tidbcloudext_dedicated_changefeed_resume.example
action "tidbcloudext_dedicated_changefeed_resume" "example" {
  config {
    changefeed_id = "1234567890"
  }
}
