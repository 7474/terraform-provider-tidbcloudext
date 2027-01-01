resource "tidbcloudext_dedicated_changefeed" "example" {
  cluster_id           = tidbcloudext_dedicated_cluster.example.cluster_id
  name                 = "to-kafka"
  replication_capacity = data.tidbcloudext_dedicated_changefeed_rcus.example.rcus[0].name
  downstream_type      = "KAFKA"
  network_info = {
    network_type = "NETWORK_TYPE_PUBLIC"
  }
  table_config = {
    mode         = "IGNORE_NOT_SUPPORT_TABLE"
    filter_rules = ["app.*"]
  }
  start_position = {
    mode = "FROM_NOW"
  }
  kafka = {
    broker = {
      version          = "KAFKA_VERSION_3XX"
      broker_endpoints = "kafka.example.com:9092"
      use_tls          = true
    }
    authentication = {
      auth_type = "SASL_SCRAM_SHA_512"
      username  = "tidb"
      password  = var.kafka_password
    }
    data_format = {
      protocol = "PROTOCOL_CANAL_JSON"
    }
    topic_partition_config = {
      dispatch_type      = "DISPATCH_TYPE_BY_TABLE"
      topic_prefix       = "tidb"
      separator          = "_"
      replication_factor = 3
      partition_num      = 6
    }
  }
}

data "tidbcloudext_dedicated_changefeed_rcus" "example" {}

variable "kafka_password" {
  type      = string
  sensitive = true
}
