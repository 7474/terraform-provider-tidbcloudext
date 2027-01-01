data "tidbcloudext_dedicated_node_spec" "example" {
  region_id      = "aws-us-east-1"
  component_type = "TIKV"
  node_spec_key  = "8C32G"
}
