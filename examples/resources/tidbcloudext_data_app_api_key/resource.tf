resource "tidbcloudext_data_app_api_key" "example" {
  data_app_id    = tidbcloudext_data_app.example.data_app_id
  description    = "Web application"
  role           = "READ_ONLY"
  rate_limit_rpm = 100
}
