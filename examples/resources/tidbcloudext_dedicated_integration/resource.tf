resource "tidbcloudext_dedicated_integration" "datadog" {
  cluster_id = tidbcloudext_dedicated_cluster.example.cluster_id
  type       = "DATADOG"
  datadog = {
    api_key = var.datadog_api_key
    site    = "US1"
  }
}

resource "tidbcloudext_dedicated_integration" "example" {
  cluster_id = tidbcloudext_dedicated_cluster.example.cluster_id
  type       = "PROMETHEUS"
  prometheus = {}
}

variable "datadog_api_key" {
  type      = string
  sensitive = true
}
