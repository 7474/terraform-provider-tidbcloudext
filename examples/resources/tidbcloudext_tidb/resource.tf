# Elastic Mode
resource "tidbcloudext_tidb" "example" {
  display_name             = "example"
  region_id                = "aws-us-east-1"
  service_plan             = "Premium"
  baseline_rcu             = 5000
  root_password_wo         = var.root_password # Not stored in the state
  root_password_wo_version = 1
}

# Limited Mode, restored from a backup
resource "tidbcloudext_tidb" "restored" {
  display_name = "restored"
  region_id    = "aws-us-east-1"
  service_plan = "Premium"
  max_rcu      = 20000
  restore = {
    restore_mode   = "PITR"
    source_tidb_id = tidbcloudext_tidb.example.tidb_id
    point_in_time  = "2026-01-02T03:04:05Z"
  }
}

variable "root_password" {
  type      = string
  sensitive = true
  ephemeral = true
}
