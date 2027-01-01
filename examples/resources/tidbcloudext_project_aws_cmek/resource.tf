resource "tidbcloudext_project" "cmek" {
  name             = "example"
  aws_cmek_enabled = true
}

resource "tidbcloudext_project_aws_cmek" "example" {
  project_id = tidbcloudext_project.cmek.project_id
  specs = [{
    region  = "us-east-1"
    kms_arn = "arn:aws:kms:us-east-1:123456789012:key/12345678-1234-1234-1234-123456789012"
  }]
}
