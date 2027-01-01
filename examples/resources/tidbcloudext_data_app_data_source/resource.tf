resource "tidbcloudext_data_app_data_source" "example" {
  data_app_id = tidbcloudext_data_app.example.data_app_id
  cluster_id  = tidbcloudext_serverless_cluster.example.cluster_id
}
