# Run: terraform apply -invoke action.tidbcloudext_members_batch_update.example
action "tidbcloudext_members_batch_update" "example" {
  config {
    users = [{
      user_id = "1234567890"
      org_role = {
        rbac_role = "org:member"
      }
    }]
  }
}
