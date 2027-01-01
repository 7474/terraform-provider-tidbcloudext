# Run: terraform apply -invoke action.tidbcloudext_data_app_endpoint_test.example
action "tidbcloudext_data_app_endpoint_test" "example" {
  config {
    data_app_id = "dataapp-AbCdEfGh"
    endpoint_id = "1234567"
    args = [{
      items = {
        id = "1"
      }
    }]
  }
}
