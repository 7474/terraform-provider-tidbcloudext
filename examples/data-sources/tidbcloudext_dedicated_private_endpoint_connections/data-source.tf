# All connections of a project
data "tidbcloudext_dedicated_private_endpoint_connections" "example" {
  cluster_id         = "-"
  tidb_node_group_id = "-"
  project_id         = "1234567890"
}
