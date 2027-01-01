resource "tidbcloudext_api_key" "example" {
  display_name = "deployment"
  project_id   = "1234567890"
  role         = "project:readonly"
}

# An API key of the organization
resource "tidbcloudext_api_key" "organization" {
  display_name = "billing"
  project_id   = "0"
  role         = "org:billing_viewer"
}
