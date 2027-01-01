package provider

import (
	"context"
	"strings"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

func serverlessResources() []*resourceDefinition {
	return []*resourceDefinition{
		{
			name: "serverless_cluster",
			description: "Manages a TiDB Cloud Starter or TiDB Cloud Essential instance. An instance with `auto_scaling` is an Essential instance, and any other instance is a Starter instance.\n\n" +
				"-> Essential instances with the TiDB version `CLOUD.202603.x` or later are managed with `tidbcloudext_tidb`.",
			service: apispec.Serverless,
			ids:     []string{"cluster_id"},
			create:  post("/clusters"),
			read:    get("/clusters/{clusterId}"), readQuery: map[string]string{"view": "FULL"},
			delete: remove("/clusters/{clusterId}"),
			others: []*operation{patch("/clusters/{cluster.clusterId}")},
			inPlace: []string{
				"display_name", "spending_limit", "automated_backup_policy", "endpoints", "labels", "auto_scaling",
			},
			check:   &stateCheck{path: "state", ready: []string{"ACTIVE"}},
			timeout: 30 * time.Minute,
			adjust: func(as attributes) attributes {
				as.get("region.name").require()
				as.get("root_password").makeImmutable()
				// The API returns zeros instead of the one that does not apply.
				as.get("spending_limit").conflictsWith = []string{"auto_scaling"}
				as.get("auto_scaling").conflictsWith = []string{"spending_limit"}
				for _, name := range []string{"spending_limit", "auto_scaling"} {
					as.get(name).group = "capacity"
					as.get(name).clearWhenAbsent = true
				}
				return as
			},
			customUpdate: updateServerlessCluster,
		},
		{
			name:        "serverless_branch",
			description: "Manages a branch of a TiDB Cloud Starter or TiDB Cloud Essential instance. Use the action `tidbcloudext_serverless_branch_reset` to reset a branch to its parent.",
			service:     apispec.Serverless,
			ids:         []string{"cluster_id", "branch_id"},
			create:      post("/clusters/{clusterId}/branches"),
			read:        get("/clusters/{clusterId}/branches/{branchId}"), readQuery: map[string]string{"view": "FULL"},
			delete:  remove("/clusters/{clusterId}/branches/{branchId}"),
			check:   &stateCheck{path: "state", ready: []string{"ACTIVE"}},
			timeout: 30 * time.Minute,
		},
		{
			name:        "serverless_export",
			description: "Exports data from a TiDB Cloud Starter or TiDB Cloud Essential instance.\n\n-> This resource is the record of a task. Changing an argument starts another export.",
			service:     apispec.Serverless,
			ids:         []string{"cluster_id", "export_id"},
			create:      post("/clusters/{clusterId}/exports"),
			read:        get("/clusters/{clusterId}/exports/{exportId}"), delete: remove("/clusters/{clusterId}/exports/{exportId}"),
			cancel: post("/clusters/{clusterId}/exports/{exportId}:cancel"),
			check: &stateCheck{
				path: "state", ready: []string{"SUCCEEDED"}, failed: []string{"FAILED", "CANCELED", "EXPIRED"}, message: "reason",
			},
			checkOptional: true, task: true, timeout: 6 * time.Hour,
		},
		{
			name: "serverless_import",
			description: "Imports data into a TiDB Cloud Starter or TiDB Cloud Essential instance.\n\n" +
				"-> This resource is the record of a task. Changing an argument starts another import. Destroying the resource cancels a running import, but does not remove imported data.",
			service: apispec.Serverless,
			ids:     []string{"cluster_id", "import_id"},
			rename:  map[string]string{"id": "import_id"},
			create:  post("/clusters/{clusterId}/imports"),
			read:    get("/clusters/{clusterId}/imports/{id}"),
			cancel:  post("/clusters/{clusterId}/imports/{id}:cancel"),
			check: &stateCheck{
				path: "state", ready: []string{"COMPLETED"}, failed: []string{"FAILED", "CANCELED"}, message: "message",
			},
			checkOptional: true, task: true, timeout: 6 * time.Hour,
			adjust: without("creation_details"),
		},
	}
}

// updateServerlessCluster sends one request for each field that changed. The
// update mask is a path to the field. It excludes the fields of endpoints that
// are read-only.
func updateServerlessCluster(ctx context.Context, c *resourceCall) error {
	operation := c.definition.others[0]
	fields := fieldNamed(operation.spec(c.definition.service).Body(), "cluster")
	for _, mask := range []string{
		"displayName",
		"spendingLimit.monthly",
		"autoScaling",
		"automatedBackupPolicy",
		"endpoints.public.disabled",
		"endpoints.public.authorizedNetworks",
		"labels",
	} {
		a, config, state := at(c.attributes(), strings.Split(mask, "."), c.config, c.state)
		if !a.differs(config, state) {
			continue
		}
		// The mask replaces the whole field. Complete it with the values that
		// are not configured.
		value := overlay(a, config, state)
		cluster := encode(fields, nest(c.attributes(), strings.Split(mask, "."), value))
		if _, err := c.call(ctx, operation, object{"cluster": cluster, "updateMask": mask}); err != nil {
			return err
		}
	}
	return nil
}

// at returns the attribute and its values at a path of JSON names.
func at(as attributes, path []string, config, state any) (a *attribute, c, s any) {
	for _, candidate := range as {
		if candidate.JSON != path[0] || candidate.writeOnly {
			continue
		}
		configObject, _ := config.(object)
		stateObject, _ := state.(object)
		c, s = configObject[candidate.Name], stateObject[candidate.Name]
		if len(path) == 1 {
			return candidate, c, s
		}
		return at(candidate.fields, path[1:], c, s)
	}
	panic("field " + path[0] + " does not exist")
}

// nest returns an object that has only the value at a path of JSON names.
func nest(as attributes, path []string, value any) object {
	a, _, _ := at(as, path[:1], nil, nil)
	if len(path) > 1 {
		value = nest(a.fields, path[1:], value)
	}
	return object{a.Name: value}
}

// overlay completes a configured object with the values of the state.
func overlay(a *attribute, config, state any) any {
	configObject, ok := config.(object)
	stateObject, _ := state.(object)
	if !ok || a.Kind != apispec.Object {
		return config
	}
	result := object{}
	for _, field := range a.fields {
		c, s := configObject[field.Name], stateObject[field.Name]
		if c == nil {
			result[field.Name] = s
		} else {
			result[field.Name] = overlay(field, c, s)
		}
	}
	return result
}
