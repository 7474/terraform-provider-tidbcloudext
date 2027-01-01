data "tidbcloudext_tidb_cloud_provider_info" "example" {
  tidb_id = "1234567890"
}

# Allow the instance to assume an IAM role, for example for a changefeed.
data "aws_iam_policy_document" "assume_role" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "AWS"
      identifiers = [data.tidbcloudext_tidb_cloud_provider_info.example.tidb_cloud_account_id]
    }
    condition {
      test     = "StringEquals"
      variable = "sts:ExternalId"
      values   = [data.tidbcloudext_tidb_cloud_provider_info.example.tidb_cloud_account_external_id]
    }
  }
}
