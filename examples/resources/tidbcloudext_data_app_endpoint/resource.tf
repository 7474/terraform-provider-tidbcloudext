resource "tidbcloudext_data_app_endpoint" "example" {
  data_app_id  = tidbcloudext_data_app_data_source.example.data_app_id
  cluster_id   = tidbcloudext_data_app_data_source.example.cluster_id
  display_name = "/users"
  path         = "/users"
  method       = "GET"
  sql_template = "USE app; SELECT * FROM users WHERE id = $${id};"
  params = [{
    name     = "id"
    type     = "integer"
    required = true
  }]
  settings = {
    timeout            = 5000
    row_limit          = 50
    pagination_enabled = false
    cache_enabled      = false
    cache_ttl          = 30
  }
}
