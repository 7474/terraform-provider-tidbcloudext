# Run: terraform apply -invoke action.tidbcloudext_member_resend_invitation.example
action "tidbcloudext_member_resend_invitation" "example" {
  config {
    user_id = "1234567890"
  }
}
