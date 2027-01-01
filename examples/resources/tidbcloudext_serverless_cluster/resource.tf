# A TiDB Cloud Starter instance
resource "tidbcloudext_serverless_cluster" "starter" {
  display_name = "starter"
  region = {
    name = "regions/aws-us-east-1"
  }
  spending_limit = {
    monthly = 1000 # US cents
  }
  labels = {
    "tidb.cloud/project" = "1234567890"
  }
}

# A TiDB Cloud Essential instance
resource "tidbcloudext_serverless_cluster" "example" {
  display_name = "essential"
  region = {
    name = "regions/aws-us-east-1"
  }
  auto_scaling = {
    min_rcu = 2000
    max_rcu = 10000
  }
  automated_backup_policy = {
    start_time     = "18:00"
    retention_days = 14
  }
  endpoints = {
    public = {
      authorized_networks = [{
        display_name     = "office"
        start_ip_address = "203.0.113.0"
        end_ip_address   = "203.0.113.255"
      }]
    }
  }
}
