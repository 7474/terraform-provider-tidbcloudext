resource "tidbcloudext_serverless_import" "example" {
  cluster_id = tidbcloudext_serverless_cluster.example.cluster_id
  import_options = {
    file_type = "CSV"
    csv_format = {
      header = true
    }
  }
  source = {
    type = "S3"
    s3 = {
      uri       = "s3://example-bucket/import/"
      auth_type = "ACCESS_KEY"
      access_key = {
        id                = "AKIAIOSFODNN7EXAMPLE"
        secret_wo         = var.secret_access_key # Not stored in the state
        secret_wo_version = 1
      }
    }
  }
}

variable "secret_access_key" {
  type      = string
  sensitive = true
  ephemeral = true
}
