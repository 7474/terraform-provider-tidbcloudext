package provider

import (
	"errors"
	"fmt"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

func actionDefinitions() []*actionDefinition {
	cluster := get("/clusters/{clusterId}")
	changefeed := get("/changefeeds/{changefeedId}")
	paused := &stateCheck{path: "state", ready: []string{"PAUSED"}}
	running := &stateCheck{path: "state", ready: []string{"RUNNING", "WARNING"}, failed: []string{"FAILED"}, message: "error"}
	canceled := &stateCheck{path: "state", ready: []string{"CANCELED"}, failed: []string{"COMPLETED", "FAILED"}, message: "message"}

	return []*actionDefinition{
		{
			name: "member_resend_invitation", service: apispec.IAM,
			description: "Sends the invitation email again to a member who has not accepted the invitation.",
			invoke:      post("/members/{user_id}/resendInvitation"),
		},
		{
			name: "members_batch_update", service: apispec.IAM,
			description: "Replaces the roles of up to 100 members in a single request.\n\n" +
				"~> Do not use this action for members that are managed with `tidbcloudext_member`.",
			invoke:  post("/members/batchUpdate"),
			summary: summarizeBatchUpdate,
		},
		{
			name: "serverless_branch_reset", service: apispec.Serverless,
			description: "Resets a branch of a TiDB Cloud Starter or Essential instance to the current state of its parent.\n\n~> This discards all changes in the branch.",
			invoke:      post("/clusters/{clusterId}/branches/{branchId}:reset"),
			read:        get("/clusters/{clusterId}/branches/{branchId}"),
			check:       &stateCheck{path: "state", ready: []string{"ACTIVE"}},
		},
		{
			name: "serverless_export_cancel", service: apispec.Serverless,
			description: "Cancels an export task of a TiDB Cloud Starter or Essential instance.",
			invoke:      post("/clusters/{clusterId}/exports/{exportId}:cancel"),
			read:        get("/clusters/{clusterId}/exports/{exportId}"),
			check:       &stateCheck{path: "state", ready: []string{"CANCELED"}, failed: []string{"SUCCEEDED", "FAILED"}, message: "reason"},
		},
		{
			name: "serverless_import_cancel", service: apispec.Serverless,
			description: "Cancels an import task of a TiDB Cloud Starter or Essential instance.",
			invoke:      post("/clusters/{clusterId}/imports/{id}:cancel"),
			rename:      map[string]string{"id": "import_id"},
			read:        get("/clusters/{clusterId}/imports/{id}"),
			check:       canceled,
		},
		{
			name: "dedicated_cluster_pause", service: apispec.Dedicated,
			description: "Pauses a TiDB Cloud Dedicated cluster.",
			invoke:      post("/clusters/{clusterId}:pauseCluster"),
			read:        cluster, check: paused,
		},
		{
			name: "dedicated_cluster_resume", service: apispec.Dedicated,
			description: "Resumes a paused TiDB Cloud Dedicated cluster.",
			invoke:      post("/clusters/{clusterId}:resumeCluster"),
			read:        cluster, check: &stateCheck{path: "state", ready: []string{"ACTIVE"}},
		},
		{
			name: "dedicated_cluster_reset_root_password", service: apispec.Dedicated,
			description: "Sets a new root password for a TiDB Cloud Dedicated cluster.\n\n-> For a cluster that is managed with `tidbcloudext_dedicated_cluster`, change the password there.",
			invoke:      post("/clusters/{clusterId}:resetRootPassword"),
		},
		{
			name: "dedicated_import_cancel", service: apispec.Dedicated,
			description: "Cancels an import task of a TiDB Cloud Dedicated cluster.",
			invoke:      post("/clusters/{clusterId}/imports/{importId}:cancel"),
			read:        get("/clusters/{clusterId}/imports/{importId}"),
			check:       canceled,
		},
		{
			name: "dedicated_changefeed_pause", service: apispec.Dedicated,
			description: "Pauses a changefeed of a TiDB Cloud Dedicated cluster.",
			invoke:      post(changefeedPause),
			read:        changefeed, check: paused,
		},
		{
			name: "dedicated_changefeed_resume", service: apispec.Dedicated,
			description: "Resumes a paused changefeed of a TiDB Cloud Dedicated cluster.",
			invoke:      post(changefeedResume),
			read:        changefeed, check: running,
		},
		{
			name: "tidb_reset_root_password", service: apispec.Premium,
			description: "Sets a new root password for a TiDB Cloud Premium or Essential instance.\n\n-> For an instance that is managed with `tidbcloudext_tidb`, change the password there.",
			invoke:      post("/tidbs/{tidbId}:resetRootPassword"),
		},
		{
			name: "tidb_changefeed_pause", service: apispec.Premium,
			description: "Pauses a changefeed of a TiDB Cloud Premium or Essential instance.",
			invoke:      post(changefeedPause),
			read:        changefeed, check: paused,
		},
		{
			name: "tidb_changefeed_resume", service: apispec.Premium,
			description: "Resumes a paused changefeed of a TiDB Cloud Premium or Essential instance.",
			invoke:      post(changefeedResume),
			read:        changefeed, check: running,
		},
		{
			name: "data_app_endpoint_test", service: apispec.DataService,
			description: "Executes an endpoint of a Data App with test values for its parameters. The action fails if the endpoint returns an error.",
			invoke:      post("/v1beta1/{endpoint.name}/test").at(dataAppEndpointURL + "/test"),
			summary:     summarizeEndpointTest,
		},
	}
}

// summarizeBatchUpdate reports the members that could not be updated, because
// the request succeeds as a whole.
func summarizeBatchUpdate(response object) (string, error) {
	results, _ := response["results"].([]any)
	var failures []error
	for _, element := range results {
		result, _ := element.(object)
		if result["success"] == true {
			continue
		}
		detail, _ := result["error"].(object)
		failures = append(failures, fmt.Errorf("member %s: %s %s", stringify(result["userId"]), stringify(detail["code"]), stringify(detail["message"])))
	}
	return fmt.Sprintf("Updated %d of %d members.", len(results)-len(failures), len(results)), errors.Join(failures...)
}

func summarizeEndpointTest(response object) (string, error) {
	code, message := lookup(response, "data.result.code"), lookup(response, "data.result.message")
	if code != "200" {
		return "", fmt.Errorf("the endpoint returned the code %s: %s", code, message)
	}
	return fmt.Sprintf("The endpoint returned %s rows in %s.", lookup(response, "data.result.rowCount"), lookup(response, "data.result.latency")), nil
}

func ephemeralDefinitions() []*ephemeralDefinition {
	return []*ephemeralDefinition{{
		name: "msp_customer_signup_url", service: apispec.MSP,
		description: "Creates a signup URL for a customer of a managed service provider (MSP).",
		deprecation: mspDeprecation,
		open:        post("/customerSignupUrl"),
	}}
}
