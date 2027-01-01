resource "tidbcloudext_dedicated_cluster" "example" {
  display_name             = "example"
  region_id                = "aws-us-east-1"
  root_password_wo         = var.root_password # Not stored in the state
  root_password_wo_version = 1
  labels = {
    "tidb.cloud/project" = "1234567890"
  }
  tidb_node_setting = {
    node_spec_key = "8C16G"
    tidb_node_groups = [{
      node_count = 2
    }]
  }
  tikv_node_setting = {
    node_spec_key   = "8C32G"
    node_count      = 3
    storage_size_gi = 500
    storage_type    = "Standard"
  }
}

variable "root_password" {
  type      = string
  sensitive = true
  ephemeral = true
}
