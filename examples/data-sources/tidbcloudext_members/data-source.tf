data "tidbcloudext_members" "owners" {
  roles = ["org:owner"]
}

output "owners" {
  value = data.tidbcloudext_members.owners.members[*].email
}
