resource "tidbcloudext_tidb_changefeed" "example" {
  tidb_id             = tidbcloudext_tidb.example.tidb_id
  name                = "to-s3"
  changefeed_capacity = data.tidbcloudext_tidb_changefeed_ccus.example.ccus[0].name
  downstream_type     = "S3"
  table_config = {
    mode         = "IGNORE_NOT_SUPPORT_TABLE"
    filter_rules = ["app.*"]
  }
  start_position = {
    mode = "FROM_NOW"
  }
  s3 = {
    endpoint = {
      s3_uri               = "s3://example-bucket/changefeed/"
      auth_type            = "S3_AUTH_TYPE_ASSUME_ROLE"
      iam_assumed_role_arn = "arn:aws:iam::123456789012:role/tidb-changefeed"
    }
    data_format = {
      protocol       = "PROTOCOL_CANAL_JSON"
      date_separator = "DAY"
    }
  }
}

data "tidbcloudext_tidb_changefeed_ccus" "example" {}
