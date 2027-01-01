resource "aws_vpc_endpoint" "tidb" {
  vpc_id            = "vpc-0123456789abcdef0"
  vpc_endpoint_type = "Interface"
  service_name      = tidbcloudext_v1beta_private_endpoint_service.example.name
}

resource "tidbcloudext_v1beta_private_endpoint" "example" {
  project_id    = tidbcloudext_v1beta_private_endpoint_service.example.project_id
  cluster_id    = tidbcloudext_v1beta_private_endpoint_service.example.cluster_id
  endpoint_name = aws_vpc_endpoint.tidb.id
}
