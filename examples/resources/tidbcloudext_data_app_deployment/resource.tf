resource "tidbcloudext_data_app_deployment" "example" {
  data_app_id = tidbcloudext_data_app.example.data_app_id
  description = "Deployed with Terraform"
  triggers = {
    endpoint = sha256(jsonencode([
      tidbcloudext_data_app_endpoint.example.sql_template,
      tidbcloudext_data_app_endpoint.example.settings,
    ]))
  }
}
