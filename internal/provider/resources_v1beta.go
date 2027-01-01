package provider

import (
	"context"
	"slices"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

const (
	v1betaProjects = "/api/v1beta/projects"
	v1betaProject  = v1betaProjects + "/{project_id}"
	v1betaCluster  = v1betaProject + "/clusters/{cluster_id}"
)

func v1betaResources() []*resourceDefinition {
	backupCheck := &stateCheck{path: "status", ready: []string{"SUCCESS"}, failed: []string{"FAILED"}}
	return []*resourceDefinition{
		{
			name: "project",
			description: "Manages a project, which groups clusters and the access to them.\n\n" +
				"~> The API can neither change nor delete a project. Destroying this resource removes the project only from the state, and changing an argument creates another project.",
			service: apispec.V1Beta,
			ids:     []string{"project_id"}, idField: "id",
			create: post(v1betaProjects),
			read:   get(v1betaProjects), readList: "items",
			adjust: without("id"),
		},
		{
			name: "project_aws_cmek",
			description: "Configures AWS customer-managed encryption keys (CMEK) for a project that was created with `aws_cmek_enabled`.\n\n" +
				"~> The API can neither change nor delete this configuration. Destroying this resource removes it only from the state.",
			service: apispec.V1Beta,
			ids:     []string{"project_id"},
			create:  post(v1betaProject + "/aws-cmek"),
			read:    get(v1betaProject + "/aws-cmek"),
			adjust: func(as attributes) attributes {
				as.get("specs").inResponse = true
				as.get("specs").elem.fields.walk(func(_ string, a *attribute) { a.inResponse = true })
				return as.without("items")
			},
			normalize: func(response, _ object) object {
				if items, ok := response["items"]; ok {
					response["specs"] = items
				}
				return response
			},
		},
		{
			name: "v1beta_cluster",
			description: "Manages a cluster with the v1beta API.\n\n" +
				"-> The newer APIs have more features. Prefer `tidbcloudext_dedicated_cluster`, `tidbcloudext_serverless_cluster` and `tidbcloudext_tidb` for new clusters.",
			service: apispec.V1Beta,
			ids:     []string{"project_id", "cluster_id"}, idField: "id",
			create: post(v1betaProject + "/clusters"),
			read:   get(v1betaCluster), update: patch(v1betaCluster), delete: remove(v1betaCluster),
			check:   &stateCheck{path: "status.cluster_status", ready: []string{"AVAILABLE", "PAUSED"}},
			timeout: 2 * time.Hour,
			adjust: func(as attributes) attributes {
				config := as.get("config")
				config.get("root_password").makeImmutable()
				config.get("ip_access_list").makeImmutable()
				for _, field := range fieldNamed(patch(v1betaCluster).spec(apispec.V1Beta).Body(), "config") {
					if field.Name == "paused" {
						field.Description += " A new cluster cannot be paused."
						config.fields = append(config.fields, &attribute{Field: field, optional: true, computed: true, inResponse: true})
					}
				}
				return as.without("id")
			},
			normalize:    normalizePaused,
			customUpdate: updateV1BetaCluster,
		},
		{
			name:        "v1beta_backup",
			description: "Creates a manual backup of a cluster with the v1beta API. Destroying this resource deletes the backup.",
			service:     apispec.V1Beta,
			ids:         []string{"project_id", "cluster_id", "backup_id"}, idField: "id",
			create: post(v1betaCluster + "/backups"),
			read:   get(v1betaCluster + "/backups/{backup_id}"), delete: remove(v1betaCluster + "/backups/{backup_id}"),
			check: backupCheck, checkOptional: true, timeout: 2 * time.Hour,
			adjust: without("id"),
		},
		{
			name: "v1beta_restore",
			description: "Restores a backup to a new cluster with the v1beta API.\n\n" +
				"-> This resource is the record of a task. Destroying it does not delete the restored cluster, which can be imported to manage it.",
			service: apispec.V1Beta,
			ids:     []string{"project_id", "restore_id"}, idField: "id",
			create: post(v1betaProject + "/restores"),
			read:   get(v1betaProject + "/restores/{restore_id}"),
			check:  &stateCheck{path: "status", ready: []string{"SUCCESS"}, failed: []string{"FAILED"}, message: "error_message"}, checkOptional: true,
			timeout: 4 * time.Hour,
			task:    true,
			adjust: func(as attributes) attributes {
				as.get("cluster_id").Description = "The ID of the cluster that the backup belongs to. The restored cluster is in `cluster`."
				return as.without("id")
			},
		},
		{
			name: "v1beta_private_endpoint_service",
			description: "Creates the private endpoint service of a cluster with the v1beta API.\n\n" +
				"~> The API cannot delete a private endpoint service. Destroying this resource removes it only from the state.",
			service: apispec.V1Beta,
			ids:     []string{"project_id", "cluster_id"},
			create:  post(v1betaCluster + "/private_endpoint_service"), createResult: "private_endpoint_service",
			read: get(v1betaCluster + "/private_endpoint_service"), readResult: "private_endpoint_service",
			check:   &stateCheck{path: "status", ready: []string{"ACTIVE"}},
			timeout: time.Hour,
		},
		{
			name:        "v1beta_private_endpoint",
			description: "Connects a private endpoint to a cluster with the v1beta API.",
			service:     apispec.V1Beta,
			ids:         []string{"project_id", "cluster_id", "endpoint_id"}, idField: "id",
			create: post(v1betaCluster + "/private_endpoints"), createResult: "private_endpoint",
			read: get(v1betaCluster + "/private_endpoints"), readList: "endpoints",
			delete:  remove(v1betaCluster + "/private_endpoints/{endpoint_id}"),
			check:   &stateCheck{path: "status", ready: []string{"ACTIVE"}, failed: []string{"FAILED"}, message: "message"},
			timeout: time.Hour,
			adjust: func(as attributes) attributes {
				as.get("endpoint_name").require()
				return as.without("id")
			},
		},
	}
}

func (a *attribute) get(path string) *attribute {
	if a.elem != nil {
		return a.elem.fields.get(path)
	}
	return a.fields.get(path)
}

// normalizePaused derives the argument paused, which is not in the response.
func normalizePaused(response, _ object) object {
	if config, ok := response["config"].(object); ok {
		if status := lookup(response, "status.cluster_status"); status != "" {
			config["paused"] = slices.Contains([]string{"PAUSED", "PAUSING"}, status)
		}
	}
	return response
}

// updateV1BetaCluster changes the components and the pause in two requests,
// because the API rejects a request with both.
func updateV1BetaCluster(ctx context.Context, c *resourceCall) error {
	config, _ := c.config["config"].(object)
	state, _ := c.state["config"].(object)
	attributes := c.attributes().get("config").fields
	resume := attributes.get("paused").differs(config["paused"], state["paused"]) && config["paused"] == false
	pause := attributes.get("paused").differs(config["paused"], state["paused"]) && config["paused"] == true

	setPaused := func(paused bool, ready string) error {
		if _, err := c.call(ctx, c.definition.update, object{"config": object{"paused": paused}}); err != nil {
			return err
		}
		_, err := c.api.wait(ctx, &stateCheck{path: c.definition.check.path, ready: []string{ready}}, c.readObject, nil)
		return err
	}
	// A paused cluster cannot be changed.
	if resume {
		if err := setPaused(false, "AVAILABLE"); err != nil {
			return err
		}
	}
	if attributes.get("components").differs(config["components"], state["components"]) {
		fields := fieldNamed(c.definition.update.spec(c.definition.service).Body(), "config")
		components := encode(fields, object{"components": config["components"]})
		if _, err := c.call(ctx, c.definition.update, object{"config": components}); err != nil {
			return err
		}
		if _, err := c.waitReady(ctx); err != nil {
			return err
		}
	}
	if pause {
		return setPaused(true, "PAUSED")
	}
	return nil
}
