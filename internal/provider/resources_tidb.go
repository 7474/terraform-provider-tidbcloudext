package provider

import (
	"context"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
	"github.com/7474/terraform-provider-tidbcloudext/internal/client"
)

func tidbResources() []*resourceDefinition {
	restore := post("/tidbs:restore")
	deleteBackup := remove("/backups/{backupId}")
	return []*resourceDefinition{
		{
			name: "tidb",
			description: "Manages a TiDB Cloud Premium instance, or a TiDB Cloud Essential instance with the TiDB version `CLOUD.202603.x` or later, with the v1beta2 API.\n\n" +
				"Set `baseline_rcu` to use the Elastic Mode, or `max_rcu` to use the Limited Mode. See [Capacity modes](https://docs.pingcap.com/tidbcloud/api/v1beta2/#section/Capacity-modes).",
			service: apispec.Premium,
			ids:     []string{"tidb_id"},
			create:  post("/tidbs"),
			read:    get("/tidbs/{tidbId}"), update: patch("/tidbs/{tidb.tidbId}"), delete: remove("/tidbs/{tidbId}"),
			resetPassword: post("/tidbs/{tidbId}:resetRootPassword"),
			others:        []*operation{restore},
			check:         clusterCheck,
			timeout:       2 * time.Hour,
			adjust: func(as attributes) attributes {
				for _, name := range []string{"baseline_rcu", "max_rcu", "min_rcu", "capacity_mode"} {
					as.get(name).group = "capacity"
					as.get(name).clearWhenAbsent = true
				}
				for _, name := range []string{"labels", "annotations", "tags"} {
					as.get(name).makeImmutable()
				}
				as.get("baseline_rcu").conflictsWith = []string{"max_rcu"}
				as.get("max_rcu").conflictsWith = []string{"baseline_rcu"}

				fields := inputs(restore.spec(apispec.Premium).Body()).without("tidb")
				return append(as, &attribute{
					Field: apispec.Field{
						Name: "restore", Kind: apispec.Object,
						Description: "Creates the instance from a backup. This has an effect only when the instance is created.",
					},
					optional: true,
					fields:   fields,
				})
			},
			customCreate: func(ctx context.Context, c *resourceCall, body object) (object, error) {
				source, ok := c.config["restore"].(object)
				if !ok {
					return c.call(ctx, c.definition.create, body)
				}
				request := encode(restore.spec(apispec.Premium).Body(), source)
				request["tidb"] = body
				response, err := c.call(ctx, restore, request)
				created, _ := response["tidb"].(object)
				return created, err
			},
		},
		{
			name:        "tidb_backup",
			description: "Creates a manual backup of a TiDB Cloud Premium or Essential instance. Destroying this resource deletes the backup.",
			service:     apispec.Premium,
			ids:         []string{"tidb_id", "backup_id"}, idField: "id",
			create: post("/tidbs/{tidbId}/backups"),
			read:   get("/tidbs/{tidbId}/backups"), readList: "backups",
			delete: remove("/tidbs/{tidbId}/backups/{backupId}"),
			others: []*operation{deleteBackup},
			check:  &stateCheck{path: "state", ready: []string{"SUCCEEDED"}, failed: []string{"FAILED", "CANCELLED"}}, checkOptional: true,
			timeout: 2 * time.Hour,
			adjust: func(as attributes) attributes {
				name := as.get("name")
				name.inResponse = true
				name.JSON = "displayName"
				return as.without("id", "display_name")
			},
			normalize: func(response, _ object) object {
				if id, ok := response["backupId"]; ok {
					response["id"] = id
				}
				return response
			},
			customDelete: func(ctx context.Context, c *resourceCall) error {
				// The first operation does not find backups of deleted instances.
				_, err := c.call(ctx, c.definition.delete, nil)
				if client.IsNotFound(err) {
					_, err = c.call(ctx, deleteBackup, nil)
				}
				return err
			},
		},
		changefeedDefinition(
			"tidb_changefeed", "tidb_id", apispec.Premium, "changefeed_capacity",
			"Manages a changefeed, which replicates data from a TiDB Cloud Premium or Essential instance to a downstream system. Use the actions `tidbcloudext_tidb_changefeed_pause` and `tidbcloudext_tidb_changefeed_resume` to pause and resume a changefeed.",
		),
	}
}
