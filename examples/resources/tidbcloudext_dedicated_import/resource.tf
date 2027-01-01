resource "tidbcloudext_dedicated_import" "example" {
  cluster_id = tidbcloudext_dedicated_cluster.example.cluster_id
  creation_details = {
    import_options = {
      file_type = "PARQUET"
    }
    source = {
      type = "S3"
      s3 = {
        uri       = "s3://example-bucket/import/"
        auth_type = "ROLE_ARN"
        role_arn  = "arn:aws:iam::123456789012:role/tidb-import"
      }
    }
  }
  wait_for_completion = true
}
