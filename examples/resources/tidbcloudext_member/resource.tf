resource "tidbcloudext_member" "example" {
  email = "user@example.com"
  org_role = {
    rbac_role = "org:member"
  }
  project_roles = [{
    rbac_role = "project:dev"
    scope_id  = "1234567890"
  }]
}
