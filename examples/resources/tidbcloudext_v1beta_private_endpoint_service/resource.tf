resource "tidbcloudext_v1beta_private_endpoint_service" "example" {
  project_id = tidbcloudext_v1beta_cluster.example.project_id
  cluster_id = tidbcloudext_v1beta_cluster.example.cluster_id
}
