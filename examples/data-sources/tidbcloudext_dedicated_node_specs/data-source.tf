data "tidbcloudext_dedicated_node_specs" "tikv" {
  region_id      = "aws-us-east-1"
  component_type = "TIKV"
}
