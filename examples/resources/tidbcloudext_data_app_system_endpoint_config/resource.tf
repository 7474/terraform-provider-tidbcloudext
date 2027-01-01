resource "tidbcloudext_data_app_system_endpoint_config" "example" {
  data_app_id = tidbcloudext_data_app.example.data_app_id
  items = [{
    type    = "system-data"
    key     = "POST:/system/query"
    enabled = true
  }]
}
