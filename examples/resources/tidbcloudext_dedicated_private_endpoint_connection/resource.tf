locals {
  node_group_id = tidbcloudext_dedicated_cluster.example.tidb_node_setting.tidb_node_groups[0].tidb_node_group_id
}

data "tidbcloudext_dedicated_private_link_service" "example" {
  cluster_id         = tidbcloudext_dedicated_cluster.example.cluster_id
  tidb_node_group_id = local.node_group_id
}

resource "aws_vpc_endpoint" "tidb" {
  vpc_id            = "vpc-0123456789abcdef0"
  vpc_endpoint_type = "Interface"
  service_name      = data.tidbcloudext_dedicated_private_link_service.example.service_name
}

resource "tidbcloudext_dedicated_private_endpoint_connection" "example" {
  cluster_id         = tidbcloudext_dedicated_cluster.example.cluster_id
  tidb_node_group_id = local.node_group_id
  endpoint_id        = aws_vpc_endpoint.tidb.id
}
