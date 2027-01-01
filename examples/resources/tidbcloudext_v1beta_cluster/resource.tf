resource "tidbcloudext_v1beta_cluster" "example" {
  project_id     = "1234567890"
  name           = "example"
  cluster_type   = "DEDICATED"
  cloud_provider = "AWS"
  region         = "us-east-1"
  config = {
    root_password = var.root_password
    components = {
      tidb = {
        node_size     = "8C16G"
        node_quantity = 1
      }
      tikv = {
        node_size        = "8C32G"
        node_quantity    = 3
        storage_size_gib = 500
      }
    }
    ip_access_list = [{
      cidr        = "203.0.113.0/24"
      description = "Office"
    }]
  }
}

variable "root_password" {
  type      = string
  sensitive = true
}
