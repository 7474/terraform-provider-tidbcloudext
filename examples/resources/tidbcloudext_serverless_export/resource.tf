resource "tidbcloudext_serverless_export" "example" {
  cluster_id = tidbcloudext_serverless_cluster.example.cluster_id
  export_options = {
    file_type   = "CSV"
    compression = "GZIP"
    filter = {
      table = {
        patterns = ["app.*"]
      }
    }
  }
  target = {
    type = "S3"
    s3 = {
      uri       = "s3://example-bucket/export/"
      auth_type = "ROLE_ARN"
      role_arn  = "arn:aws:iam::123456789012:role/tidb-export"
    }
  }
  wait_for_completion = true
}
