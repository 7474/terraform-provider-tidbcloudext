package provider

import (
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// clusterCheck accepts states in which nothing is in progress.
var clusterCheck = &stateCheck{path: "state", ready: []string{"ACTIVE", "PAUSED"}}

func dedicatedResources() []*resourceDefinition {
	const privateEndpoints = "/clusters/{clusterId}/tidbNodeGroups/{tidbNodeGroupId}/privateEndpointConnections"
	return []*resourceDefinition{
		{
			name: "dedicated_cluster",
			description: "Manages a TiDB Cloud Dedicated cluster. Use the actions `tidbcloudext_dedicated_cluster_pause` and `tidbcloudext_dedicated_cluster_resume` to pause and resume a cluster.\n\n" +
				"-> Before you create a cluster, you must [set a CIDR for the project and region](https://docs.pingcap.com/tidbcloud/set-up-vpc-peering-connections#prerequisite-set-a-cidr-for-a-region) in the TiDB Cloud console.",
			service: apispec.Dedicated,
			ids:     []string{"cluster_id"},
			create:  post("/clusters"),
			read:    get("/clusters/{clusterId}"), update: patch("/clusters/{clusterId}"), delete: remove("/clusters/{clusterId}"),
			resetPassword: post("/clusters/{clusterId}:resetRootPassword"),
			check:         clusterCheck,
			timeout:       2 * time.Hour,
			adjust: func(as attributes) attributes {
				groups := as.get("tidb_node_setting.tidb_node_groups")
				groups.Description = "The default TiDB node group of the cluster. The list must have exactly one element. The data source `tidbcloudext_dedicated_cluster` returns all node groups."
				groups.get("display_name").makeImmutable()
				as.get("labels").makeImmutable()
				// A new cluster has no ID that could be configured.
				groups.get("cluster_id").optional = false
				groups.get("cluster_id").stable = true
				as.get("tiflash_node_setting").Description += " To remove TiFlash, set `node_count` to `0`."
				return as
			},
			normalize: onlyDefaultNodeGroup,
		},
		{
			name:        "dedicated_private_endpoint_connection",
			description: "Connects a private endpoint to a TiDB node group of a TiDB Cloud Dedicated cluster.",
			service:     apispec.Dedicated,
			ids:         []string{"cluster_id", "tidb_node_group_id", "private_endpoint_connection_id"},
			create:      post(privateEndpoints),
			read:        get(privateEndpoints + "/{privateEndpointConnectionId}"),
			delete:      remove(privateEndpoints + "/{privateEndpointConnectionId}"),
			check:       &stateCheck{path: "endpointState", ready: []string{"ACTIVE"}, failed: []string{"FAILED"}, message: "message"},
			timeout:     time.Hour,
		},
		{
			name: "dedicated_import",
			description: "Imports data into a TiDB Cloud Dedicated cluster.\n\n" +
				"-> This resource is the record of a task. Changing an argument starts another import. Destroying the resource cancels a running import, but does not remove imported data.",
			service: apispec.Dedicated,
			ids:     []string{"cluster_id", "import_id"},
			create:  post("/clusters/{clusterId}/imports"),
			read:    get("/clusters/{clusterId}/imports/{importId}"),
			cancel:  post("/clusters/{clusterId}/imports/{importId}:cancel"),
			check: &stateCheck{
				path: "state", ready: []string{"COMPLETED"}, failed: []string{"FAILED", "CANCELED"}, message: "message",
			},
			checkOptional: true, task: true, timeout: 24 * time.Hour,
			adjust: func(as attributes) attributes {
				options := as.get("creation_details.import_options")
				options.fields = options.fields.without("validate_only")
				return as
			},
		},
		{
			name:        "dedicated_integration",
			description: "Manages the integration of the metrics of a TiDB Cloud Dedicated cluster with Datadog, New Relic or Prometheus.",
			service:     apispec.Dedicated,
			ids:         []string{"cluster_id", "integration_id"}, idField: "id",
			rename: map[string]string{"id": "integration_id"},
			create: post("/clusters/{clusterId}/integrations"),
			read:   get("/clusters/{clusterId}/integrations"), readList: "items",
			delete: remove("/clusters/{clusterId}/integrations/{id}"),
			adjust: func(as attributes) attributes {
				as.get("type").require()
				key := as.get("prometheus.key")
				key.sensitive, key.secretOutput, key.stable = true, true, true
				return as.without("id")
			},
		},
		changefeedDefinition(
			"dedicated_changefeed", "cluster_id", apispec.Dedicated, "replication_capacity",
			"Manages a changefeed, which replicates data from a TiDB Cloud Dedicated cluster to a downstream system. Use the actions `tidbcloudext_dedicated_changefeed_pause` and `tidbcloudext_dedicated_changefeed_resume` to pause and resume a changefeed.",
		),
	}
}

// onlyDefaultNodeGroup hides the node groups that other tools created. The
// create and update requests manage only the default group.
func onlyDefaultNodeGroup(response, _ object) object {
	setting, _ := response["tidbNodeSetting"].(object)
	groups, _ := setting["tidbNodeGroups"].([]any)
	for _, group := range groups {
		if g, ok := group.(object); ok && g["isDefaultGroup"] == true {
			setting["tidbNodeGroups"] = []any{g}
			break
		}
	}
	return response
}
