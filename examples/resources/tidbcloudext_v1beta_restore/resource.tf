resource "tidbcloudext_v1beta_restore" "example" {
  project_id = tidbcloudext_v1beta_backup.example.project_id
  backup_id  = tidbcloudext_v1beta_backup.example.backup_id
  name       = "restored"
  config = {
    root_password = var.root_password
    components = {
      tidb = {
        node_size     = "8C16G"
        node_quantity = 1
      }
      tikv = {
        node_size        = "8C32G"
        node_quantity    = 3
        storage_size_gib = 500
      }
    }
  }
  wait_for_completion = true
}

output "restored_cluster_id" {
  value = tidbcloudext_v1beta_restore.example.cluster.id
}
