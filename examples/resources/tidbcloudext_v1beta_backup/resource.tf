resource "tidbcloudext_v1beta_backup" "example" {
  project_id          = tidbcloudext_v1beta_cluster.example.project_id
  cluster_id          = tidbcloudext_v1beta_cluster.example.cluster_id
  name                = "before-migration"
  wait_for_completion = true
}
