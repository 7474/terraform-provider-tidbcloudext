resource "tidbcloudext_serverless_branch" "example" {
  cluster_id   = tidbcloudext_serverless_cluster.example.cluster_id
  display_name = "development"
}
