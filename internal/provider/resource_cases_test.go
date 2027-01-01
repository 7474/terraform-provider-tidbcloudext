package provider

import (
	"net/http"
	"testing"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

const (
	kafkaDownstream = `
  downstream_type = "KAFKA"
  network_info    = { network_type = "NETWORK_TYPE_PUBLIC" }
  kafka = {
    broker         = { version = "KAFKA_VERSION_3XX", broker_endpoints = "broker:9092" }
    authentication = { auth_type = "SASL_PLAIN", username = "user", password = "password" }
    data_format    = { protocol = "PROTOCOL_CANAL_JSON", enable_tidb_extension = false }
    topic_partition_config = {
      dispatch_type         = "DISPATCH_TYPE_BY_TABLE"
      replication_factor    = 3
      partition_num         = 6
      partition_dispatchers = [{ partition_type = "TABLE", matcher = ["*.*"] }]
    }
  }
  start_position = { mode = "FROM_NOW" }
`
	tableConfig        = "  table_config = { mode = \"FORCE_SYNC\", filter_rules = [\"db.*\", \"!db.secret\"] }\n"
	updatedTableConfig = "  table_config = { mode = \"FORCE_SYNC\", filter_rules = [\"db.*\"] }\n"
)

// changefeedHandlers emulate the rules that the API documents for changefeeds.
func changefeedHandlers(f *fakeAPI, o *fakeObjects) {
	d := o.definition
	service := d.service
	o.pending = "CREATING"
	transition := func(from, to string) fakeHandler {
		return func(r fakeRequest) (int, any) {
			stored := o.objects[r.params[0]]
			if stored["state"] != from {
				return http.StatusBadRequest, object{"message": "the changefeed is " + stored["state"].(string)}
			}
			stored["state"] = to
			return http.StatusOK, object{}
		}
	}
	f.handle(service, post(changefeedPause), transition("RUNNING", "PAUSED"))
	f.handle(service, post(changefeedResume), transition("PAUSED", "RUNNING"))
	f.handle(service, post(changefeedEdit), func(r fakeRequest) (int, any) {
		stored := o.objects[r.params[0]]
		if stored["state"] != "PAUSED" {
			return http.StatusBadRequest, object{"message": "the changefeed is not paused"}
		}
		hideSecrets(r.body)
		merge(stored, r.body)
		return http.StatusOK, stored
	})
	f.handle(service, post(changefeedScale), func(r fakeRequest) (int, any) {
		stored := o.objects[r.params[0]]
		if stored["state"] != "RUNNING" {
			return http.StatusBadRequest, object{"message": "the changefeed is not running"}
		}
		merge(stored, r.body)
		return http.StatusOK, stored
	})
}

func expectChangefeedUpdate(t *testing.T, f *fakeAPI, d *resourceDefinition) {
	for _, o := range d.others {
		if got := f.count(d.service, o); got != 1 {
			t.Errorf("%d requests for %s, want 1", got, o.path)
		}
	}
}

var lifecycleTests = map[string]lifecycleTest{
	"project": {
		config: `name = "test"`,
		keeps:  true,
	},
	"project_aws_cmek": {
		config: `
  project_id = "1"
  specs      = [{ region = "us-east-1", kms_arn = "arn:aws:kms:us-east-1:1:key/a" }]`,
		keeps: true,
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
				o.objects["1"] = object{"items": r.body["specs"]}
				return http.StatusOK, object{}
			})
		},
	},
	"v1beta_cluster": {
		config: `
  project_id     = "1"
  name           = "test"
  cluster_type   = "DEDICATED"
  cloud_provider = "AWS"
  region         = "us-east-1"
  config = {
    root_password = "password"
    ` + "components = { tidb = { node_size = \"8C16G\", node_quantity = 1 }, tikv = { node_size = \"8C32G\", node_quantity = 3, storage_size_gib = 500 } }" + `
  }`,
		updated: `
  project_id     = "1"
  name           = "test"
  cluster_type   = "DEDICATED"
  cloud_provider = "AWS"
  region         = "us-east-1"
  config = {
    root_password = "password"
    paused        = true
    ` + "components = { tidb = { node_size = \"8C16G\", node_quantity = 2 }, tikv = { node_size = \"8C32G\", node_quantity = 3, storage_size_gib = 500 } }" + `
  }`,
		setup: func(_ *fakeAPI, o *fakeObjects) {
			o.values = object{"project_id": "1", "status": object{"cluster_status": "AVAILABLE"}}
			o.pending = "CREATING"
			o.onUpdate = func(stored, body object) {
				config := body["config"].(object)
				if paused, ok := config["paused"]; ok {
					delete(config, "paused")
					status := "AVAILABLE"
					if paused == true {
						status = "PAUSED"
					}
					merge(stored, object{"status": object{"cluster_status": status}})
				}
				merge(stored, body)
			}
		},
		changed: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			if got := f.count(d.service, d.update); got != 2 {
				t.Errorf("%d update requests, want one for the components and one for the pause", got)
			}
			expectBody(t, f.sent(d.service, d.update), object{"config": object{"paused": true}})
		},
	},
	"v1beta_backup": {
		config: `
  project_id          = "1"
  cluster_id          = "2"
  name                = "test"
  wait_for_completion = true`,
		values: object{"status": "SUCCESS"}, pending: "RUNNING",
	},
	"v1beta_restore": {
		config: `
  project_id = "1"
  backup_id  = "2"
  name       = "test"
  config     = { root_password = "password" }`,
		keeps: true,
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
				o.objects["3"] = object{"id": "3", "backup_id": r.body["backup_id"], "cluster_id": "10", "status": "PENDING", "cluster": object{"id": "11"}}
				return http.StatusOK, object{"id": "3", "cluster_id": "11"}
			})
		},
	},
	"v1beta_private_endpoint_service": {
		config: "project_id = \"1\"\ncluster_id = \"2\"",
		values: object{"status": "ACTIVE"}, pending: "CREATING",
		keeps: true,
	},
	"v1beta_private_endpoint": {
		config: "project_id = \"1\"\ncluster_id = \"2\"\nendpoint_name = \"vpce-1\"",
		values: object{"status": "ACTIVE"}, pending: "PENDING",
	},
	"api_key": {
		config:  "display_name = \"test\"\nrole = \"org:member\"\nproject_id = \"0\"",
		updated: "display_name = \"changed\"\nrole = \"org:member\"\nproject_id = \"0\"",
		changed: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			expectBody(t, f.sent(d.service, d.update), object{"displayName": "changed"})
		},
	},
	"member": {
		config: `
  email         = "User@example.com"
  org_role      = { rbac_role = "org:member" }
  project_roles = [{ rbac_role = "project:dev", scope_id = "1" }, { rbac_role = "project:owner", scope_id = "2" }]`,
		updated: `
  email         = "User@example.com"
  org_role      = { rbac_role = "org:member" }
  project_roles = []`,
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
				stored := object{"userId": "5", "email": "user@example.com", "status": "Pending"}
				if !o.sparse {
					stored = sample(d.readFields())
					merge(stored, object{"userId": "5", "email": "user@example.com"})
				}
				delete(r.body, "emails")
				merge(stored, r.body)
				// The API does not guarantee the order of the roles.
				roles := stored["projectRoles"].([]any)
				stored["projectRoles"] = []any{roles[1], roles[0]}
				o.objects["5"] = stored
				return http.StatusOK, object{"success": true, "users": []any{object{"email": stored["email"], "userId": "5"}}}
			})
		},
		ignore: []string{"project_roles", "email"}, // The order and the case differ.
		changed: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			expectBody(t, f.sent(d.service, d.update), object{"projectRoles": []any{}})
		},
	},
	"serverless_cluster": {
		config: `
  display_name   = "test"
  region         = { name = "regions/aws-us-east-1" }
  root_password  = "password"
  spending_limit = { monthly = 100 }
  labels         = { team = "a" }
  automated_backup_policy = { start_time = "07:00" }
  endpoints = { public = { disabled = false, authorized_networks = [{ display_name = "all", start_ip_address = "0.0.0.0", end_ip_address = "255.255.255.255" }] } }`,
		updated: `
  display_name   = "changed"
  region         = { name = "regions/aws-us-east-1" }
  root_password  = "password"
  auto_scaling   = { min_rcu = 2000, max_rcu = 4000 }
  labels         = { team = "b" }
  automated_backup_policy = { start_time = "08:00" }
  endpoints = { public = { disabled = true, authorized_networks = [] } }`,
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			o.values = object{"state": "ACTIVE", "labels": object{"tidb.cloud/organization": "1"}}
			o.pending = "CREATING"
			f.handle(d.service, d.others[0], func(r fakeRequest) (int, any) {
				stored := o.objects[r.params[0]]
				merge(stored, r.body["cluster"].(object))
				if r.body["updateMask"] == "autoScaling" {
					delete(stored, "spendingLimit")
				}
				return http.StatusOK, stored
			})
		},
		changed: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			var masks []any
			for _, r := range f.sent(d.service, d.others[0]) {
				masks = append(masks, r.body["updateMask"])
			}
			want := []any{"displayName", "autoScaling", "automatedBackupPolicy", "endpoints.public.disabled", "endpoints.public.authorizedNetworks", "labels"}
			if !sameElements(masks, want) {
				t.Errorf("update masks = %v, want %v", masks, want)
			}
		},
		ignore: []string{"labels"}, // An import includes the labels of the API.
	},
	"serverless_branch": {
		config: "cluster_id = \"1\"\ndisplay_name = \"test\"\nparent_timestamp = \"2026-01-02T03:04:05.678+09:00\"",
		values: object{"state": "ACTIVE", "parentTimestamp": "2026-01-01T18:04:05Z"}, pending: "CREATING",
		ignore: []string{"parent_timestamp"}, // The API returns another format.
	},
	"serverless_export": {
		config: `
  cluster_id          = "1"
  display_name        = "test"
  wait_for_completion = true
  export_options      = { file_type = "CSV", filter = { table = { patterns = ["db.*"] } } }
  target = {
    type = "S3"
    s3   = { uri = "s3://bucket", auth_type = "ACCESS_KEY", access_key = { id = "id", secret = "secret" } }
  }`,
		values: object{"state": "SUCCEEDED"}, pending: "RUNNING",
		// The sample of the server has all targets.
		ignore: []string{"target"},
	},
	"serverless_import": {
		config: `
  cluster_id     = "1"
  import_options = { file_type = "CSV", csv_format = { null = "NULL", header = false } }
  source = {
    type = "S3"
    s3   = { uri = "s3://bucket", auth_type = "ROLE_ARN", role_arn = "arn:aws:iam::1:role/a" }
  }`,
		keeps:  true,
		values: object{"state": "IMPORTING"},
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
				stored := object{"clusterId": "1", "importId": "2", "state": "IMPORTING", "creationDetails": r.body}
				o.objects["2"] = stored
				return http.StatusOK, stored
			})
			f.handle(d.service, d.cancel, func(r fakeRequest) (int, any) {
				o.objects[r.params[1]]["state"] = "CANCELED"
				return http.StatusOK, object{}
			})
		},
	},
	"dedicated_cluster": {
		config: `
  display_name  = "test"
  region_id     = "aws-us-east-1"
  root_password = "password"
  labels        = { "tidb.cloud/project" = "1" }
  tidb_node_setting = { node_spec_key = "8C16G", tidb_node_groups = [{ node_count = 1 }] }
  tikv_node_setting = { node_spec_key = "8C32G", node_count = 3, storage_size_gi = 500 }`,
		updated: `
  display_name  = "changed"
  region_id     = "aws-us-east-1"
  root_password = "password2"
  labels        = { "tidb.cloud/project" = "1" }
  tidb_node_setting = { node_spec_key = "8C16G", tidb_node_groups = [{ node_count = 2 }] }
  tikv_node_setting = { node_spec_key = "8C32G", node_count = 3, storage_size_gi = 500 }
  timeouts          = { update = "3h" }`,
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			o.values = object{"state": "ACTIVE", "labels": object{"tidb.cloud/organization": "1"}}
			o.pending = "CREATING"
			create := f.handlers[operationKey(d.service, d.create)]
			f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
				group := r.body["tidbNodeSetting"].(object)["tidbNodeGroups"].([]any)[0].(object)
				merge(group, object{"tidbNodeGroupId": "9", "isDefaultGroup": true, "displayName": "DefaultGroup"})
				status, response := create(r)
				// Another tool creates a node group.
				for _, stored := range o.objects {
					setting := stored["tidbNodeSetting"].(object)
					setting["tidbNodeGroups"] = []any{object{"tidbNodeGroupId": "10", "nodeCount": 5, "isDefaultGroup": false}, group}
				}
				return status, response
			})
			o.onUpdate = func(stored, body object) {
				if setting, ok := body["tidbNodeSetting"].(object); ok {
					groups := stored["tidbNodeSetting"].(object)["tidbNodeGroups"].([]any)
					merge(groups[1].(object), setting["tidbNodeGroups"].([]any)[0].(object))
					delete(setting, "tidbNodeGroups")
				}
				merge(stored, body)
			}
			f.handle(d.service, d.resetPassword, func(r fakeRequest) (int, any) {
				if r.body["rootPassword"] != "password2" {
					return http.StatusBadRequest, nil
				}
				return http.StatusOK, object{}
			})
		},
		created: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			if got := f.sent(d.service, d.create)[0].body["port"]; got == nil {
				t.Error("the required port was not sent")
			}
		},
		changed: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			if f.count(d.service, d.update) != 1 || f.count(d.service, d.resetPassword) != 1 {
				t.Error("expected one update and one reset of the password")
			}
			if _, sent := f.sent(d.service, d.update)[0].body["tikvNodeSetting"]; sent {
				t.Error("the TiKV node setting did not change, but was sent")
			}
		},
		ignore: []string{"labels"},
	},
	"dedicated_private_endpoint_connection": {
		config: "cluster_id = \"1\"\ntidb_node_group_id = \"2\"\nendpoint_id = \"vpce-1\"",
		values: object{"endpointState": "ACTIVE", "clusterId": "1", "tidbNodeGroupId": "2"}, pending: "PENDING",
	},
	"dedicated_import": {
		config: `
  cluster_id          = "1"
  wait_for_completion = true
  creation_details = {
    import_options = { file_type = "PARQUET" }
    source         = { type = "GCS", gcs = { uri = "gs://bucket", auth_type = "SERVICE_ACCOUNT_KEY", service_account_key = "key" } }
  }`,
		values: object{"state": "COMPLETED"}, pending: "IMPORTING",
		keeps:  true,
		ignore: []string{"creation_details"}, // The sample of the server has all sources.
	},
	"dedicated_integration": {
		config: "cluster_id = \"1\"\ntype = \"DATADOG\"\ndatadog = { api_key = \"key\", site = \"US1\" }",
		// The sample of the server has all integrations.
		ignore: []string{"newrelic", "prometheus"},
	},
	"dedicated_changefeed": {
		config:  "cluster_id = \"1\"\nname = \"test\"\nreplication_capacity = \"4rcu\"\n" + kafkaDownstream + tableConfig,
		updated: "cluster_id = \"1\"\nname = \"test\"\nreplication_capacity = \"8rcu\"\n" + kafkaDownstream + updatedTableConfig,
		values:  object{"state": "RUNNING"},
		setup:   changefeedHandlers,
		changed: expectChangefeedUpdate,
		ignore:  []string{"kafka.data_format.avro_config", "mysql", "s3", "gcs", "azure_blob"},
	},
	"tidb": {
		config: `
  display_name   = "test"
  region_id      = "aws-us-east-1"
  service_plan   = "Premium"
  root_password  = "password"
  baseline_rcu   = 5000
  dual_layer_data_encryption = { default_key = {} }`,
		updated: `
  display_name   = "changed"
  region_id      = "aws-us-east-1"
  service_plan   = "Premium"
  root_password  = "password2"
  max_rcu        = 20000
  dual_layer_data_encryption = { default_key = {} }`,
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			o.values = object{"state": "ACTIVE", "capacityMode": "ELASTIC"}
			o.pending = "CREATING"
			create := f.handlers[operationKey(d.service, d.create)]
			f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
				status, response := create(r)
				for _, stored := range o.objects {
					delete(stored, "maxRcu")
					delete(stored, "minRcu")
				}
				return status, response
			})
			o.onUpdate = func(stored, body object) {
				merge(stored, body)
				if body["maxRcu"] != nil {
					delete(stored, "baselineRcu")
					merge(stored, object{"capacityMode": "MAX_RCU", "minRcu": "5000"})
				}
			}
			f.handle(d.service, d.resetPassword, func(fakeRequest) (int, any) { return http.StatusOK, object{} })
		},
		changed: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			expectBody(t, f.sent(d.service, d.update), object{"displayName": "changed", "maxRcu": "20000"})
			expectBody(t, f.sent(d.service, d.resetPassword), object{"rootPassword": "password2"})
		},
	},
	"tidb_backup": {
		config: "tidb_id = \"1\"\nname = \"test\"\nwait_for_completion = true",
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			o.pending = "RUNNING"
			f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
				stored := object{}
				if !o.sparse {
					stored = sample(d.readFields())
				}
				merge(stored, object{"id": "7", "tidbId": "1", "displayName": r.body["name"], "state": "SUCCEEDED"})
				o.objects["7"] = stored
				return http.StatusOK, object{"backupId": "7"}
			})
		},
	},
	"tidb_changefeed": {
		config:  "tidb_id = \"1\"\nname = \"test\"\nchangefeed_capacity = \"4ccu\"\n" + kafkaDownstream + tableConfig,
		updated: "tidb_id = \"1\"\nname = \"test\"\nchangefeed_capacity = \"8ccu\"\n" + kafkaDownstream + updatedTableConfig,
		values:  object{"state": "RUNNING"},
		setup:   changefeedHandlers,
		changed: expectChangefeedUpdate,
		ignore:  []string{"kafka.data_format.avro_config", "mysql", "s3"},
	},
	"data_app": {
		config:  "project_id = \"1\"\ndisplay_name = \"test\"\ncluster_ids = [\"1\", \"2\"]",
		updated: "project_id = \"1\"\ndisplay_name = \"changed\"\ncluster_ids = [\"2\", \"3\"]",
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			f.handle(d.service, d.others[0], func(r fakeRequest) (int, any) {
				stored := o.objects[r.params[0]]
				stored["clusterIds"] = append(stored["clusterIds"].([]any), r.body["clusterId"])
				return http.StatusOK, object{"clusterId": r.body["clusterId"]}
			})
			f.handle(d.service, d.others[1], func(r fakeRequest) (int, any) {
				stored := o.objects[r.params[0]]
				var rest []any
				for _, id := range stored["clusterIds"].([]any) {
					if id != r.params[1] {
						rest = append(rest, id)
					}
				}
				stored["clusterIds"] = rest
				return http.StatusOK, object{}
			})
		},
		changed: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			expectBody(t, f.sent(d.service, d.update), object{"displayName": "changed"})
		},
	},
	"data_app_data_source": {
		config: "data_app_id = \"app\"\ncluster_id = \"2\"",
	},
	"data_app_endpoint": {
		config: `
  data_app_id  = "app"
  cluster_id   = "1"
  display_name = "/users"
  path         = "/users"
  method       = "GET"
  sql_template = "SELECT 1"
  params       = [{ name = "id", type = "integer", required = true }]
  settings     = { timeout = 1000, row_limit = 50, pagination_enabled = false, cache_enabled = false, cache_ttl = 30 }`,
		updated: `
  data_app_id  = "app"
  cluster_id   = "1"
  display_name = "/users"
  path         = "/users"
  method       = "GET"
  sql_template = "SELECT 2"
  params       = [{ name = "id", type = "integer", required = true }]
  settings     = { timeout = 1000, row_limit = 50, pagination_enabled = false, cache_enabled = false, cache_ttl = 30 }`,
		created: func(t *testing.T, f *fakeAPI, d *resourceDefinition) {
			if got := f.sent(d.service, d.create)[0].body["tag"]; got != "Default" {
				t.Errorf("tag = %v, want the default of the API", got)
			}
		},
	},
	"data_app_api_key": {
		config:  "data_app_id = \"app\"\ndescription = \"test\"",
		updated: "data_app_id = \"app\"\ndescription = \"changed\"\nrate_limit_rpm = 200",
	},
	"data_app_deployment": {
		config: "data_app_id = \"app\"\ndescription = \"test\"\ntriggers = { a = \"1\" }",
		values: object{"status": "success"}, pending: "deploying",
		keeps: true,
	},
	"data_app_system_endpoint_config": {
		config:  "data_app_id = \"app\"\nitems = [{ type = \"data\", key = \"POST:/system/query\", enabled = true }]",
		updated: "data_app_id = \"app\"\nitems = [{ type = \"data\", key = \"POST:/system/query\", enabled = false }]",
		keeps:   true,
		ignore:  []string{"items"},
		setup: func(f *fakeAPI, o *fakeObjects) {
			d := o.definition
			f.handle(apispec.DataService, d.create, func(r fakeRequest) (int, any) {
				// The API returns all system endpoints.
				items := append([]any{object{"type": "data", "key": "POST:/system/other", "enabled": false}}, r.body["items"].([]any)...)
				o.objects["app"] = object{"name": "dataApps/app/systemEndpointConfig", "items": items}
				return http.StatusOK, o.objects["app"]
			})
		},
	},
	"data_app_chat2query_settings": {
		config:  "data_app_id = \"app\"\nllm_api_key = \"key\"\nlanguage_code = \"English\"",
		updated: "data_app_id = \"app\"\nllm_api_key = \"key2\"\nlanguage_code = \"English\"",
		keeps:   true,
	},
}
