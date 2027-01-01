package provider

import (
	"context"
	"slices"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

const (
	dataApps = "/v1beta1/dataApps"
	dataApp  = dataApps + "/{dataAppId}"

	// The documented path of an endpoint has a parameter for its whole name,
	// which is dataApps/{dataAppId}/endpoints/{endpointId}.
	dataAppEndpoint    = dataApps + "/{endpoint.name}"
	dataAppEndpointURL = dataApp + "/endpoints/{endpointId}"
)

func dataServiceResources() []*resourceDefinition {
	link := post(dataApp + "/dataSources")
	unlink := remove(dataApp + "/dataSources/{clusterId}")
	return []*resourceDefinition{
		{
			name:        "data_app",
			description: "Manages a Data App, which is a collection of endpoints to access data over HTTPS.",
			service:     apispec.DataService,
			ids:         []string{"data_app_id"},
			create:      post(dataApps),
			read:        get(dataApp), update: patch(dataApp), delete: remove(dataApp),
			others:  []*operation{link, unlink},
			inPlace: []string{"cluster_ids"},
			adjust: func(as attributes) attributes {
				as.get("cluster_ids").Description += " Leave this unset if you link clusters with `tidbcloudext_data_app_data_source`."
				return as
			},
			customUpdate: func(ctx context.Context, c *resourceCall) error {
				if err := c.patch(ctx); err != nil {
					return err
				}
				return linkClusters(ctx, c, link, unlink)
			},
		},
		{
			name: "data_app_data_source",
			description: "Links a cluster to a Data App, so that the endpoints of the Data App can access the data of the cluster.\n\n" +
				"~> Do not use this resource together with the argument `cluster_ids` of `tidbcloudext_data_app`.",
			service: apispec.DataService,
			ids:     []string{"data_app_id", "cluster_id"},
			create:  post(dataApp + "/dataSources"),
			read:    get(dataApp + "/dataSources/{clusterId}"),
			delete:  remove(dataApp + "/dataSources/{clusterId}"),
		},
		{
			name:        "data_app_endpoint",
			description: "Manages an endpoint of a Data App, which executes SQL statements. An endpoint is available to clients after it is deployed with `tidbcloudext_data_app_deployment`.",
			service:     apispec.DataService,
			ids:         []string{"data_app_id", "endpoint_id"},
			create:      post(dataApp + "/endpoints"),
			read:        get(dataAppEndpoint).at(dataAppEndpointURL), update: patch(dataAppEndpoint).at(dataAppEndpointURL), updateAll: true,
			delete: remove(dataAppEndpoint).at(dataAppEndpointURL),
			normalize: func(response, _ object) object {
				response["endpoint_id"] = lastSegment(response["name"])
				return response
			},
		},
		{
			name:        "data_app_api_key",
			description: "Manages an API key for the endpoints of a Data App.\n\n~> The private key is stored in the state. Protect the state accordingly.",
			service:     apispec.DataService,
			ids:         []string{"data_app_id", "api_key_id"},
			create:      post(dataApp + "/apiKeys"),
			read:        get(dataApp + "/apiKeys/{apiKeyId}"), update: patch(dataApp + "/apiKeys/{apiKeyId}"), updateAll: true,
			delete:         remove(dataApp + "/apiKeys/{apiKeyId}"),
			responseFields: dataAppAPIKeyFields,
		},
		{
			name: "data_app_deployment",
			description: "Deploys the endpoints of a Data App.\n\n" +
				"-> This resource is the record of a task. Use `triggers` to deploy again after a change. Destroying the resource does not change the deployed endpoints.",
			service: apispec.DataService,
			ids:     []string{"data_app_id", "deployment_id"},
			create:  post(dataApp + "/deployments"),
			read:    get(dataApp + "/deployments/{deploymentId}"),
			check:   &stateCheck{path: "status", ready: []string{"success"}, failed: []string{"failed"}, message: "statusErrorMessage"},
			task:    true, timeout: 20 * time.Minute,
			adjust: func(as attributes) attributes {
				return append(as, &attribute{
					Field: apispec.Field{
						Name: "triggers", Kind: apispec.Map,
						Description: "Values that start another deployment when they change. Refer to the attribute `updated_at` of the endpoints, for example.",
					},
					optional: true, local: true, forceNew: true,
				})
			},
		},
		{
			name: "data_app_system_endpoint_config",
			description: "Enables or disables the system endpoints of a Data App.\n\n" +
				"~> The configuration is a part of the Data App. Destroying this resource keeps the configuration as it is.",
			service: apispec.DataService,
			ids:     []string{"data_app_id"},
			create:  patch(dataApp + "/systemEndpointConfig"),
			read:    get(dataApp + "/systemEndpointConfig"), update: patch(dataApp + "/systemEndpointConfig"),
			normalize: onlyConfiguredEndpoints,
		},
		{
			name: "data_app_chat2query_settings",
			description: "Manages the settings of a Chat2Query Data App.\n\n" +
				"~> The settings are a part of the Data App. Destroying this resource keeps the settings as they are.",
			service: apispec.DataService,
			ids:     []string{"data_app_id"},
			create:  patch(dataApp + "/chat2querySettings"),
			read:    get(dataApp + "/chat2querySettings"), update: patch(dataApp + "/chat2querySettings"),
		},
	}
}

// onlyConfiguredEndpoints hides the system endpoints that are not configured.
func onlyConfiguredEndpoints(response, prior object) object {
	configured, _ := prior["items"].([]any)
	if len(configured) == 0 {
		return response
	}
	current, _ := response["items"].([]any)
	items := []any{}
	for _, c := range configured {
		want, _ := c.(object)
		for _, item := range current {
			if have, ok := item.(object); ok && have["key"] == want["key"] && have["type"] == want["type"] {
				items = append(items, have)
			}
		}
	}
	response["items"] = items
	return response
}

// linkClusters changes the clusters of a Data App, which are not a part of the
// update request.
func linkClusters(ctx context.Context, c *resourceCall, link, unlink *operation) error {
	if !c.changed("cluster_ids") {
		return nil
	}
	want, _ := c.config["cluster_ids"].([]any)
	have, _ := c.state["cluster_ids"].([]any)
	for _, id := range want {
		if !slices.Contains(have, id) {
			if _, err := c.call(ctx, link, object{"clusterId": id}); err != nil {
				return err
			}
		}
	}
	for _, id := range have {
		if !slices.Contains(want, id) {
			ids := object{"data_app_id": c.ids["data_app_id"], "cluster_id": id}
			if _, err := c.api.call(ctx, c.definition.service, unlink, nil, ids, nil, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// dataAppAPIKeyFields returns the fields of an API key. The API documents the
// response of the operations for a single key with the fields of the request.
// Only the list has the correct fields.
func dataAppAPIKeyFields() []apispec.Field {
	return fieldNamed(get(dataApp+"/apiKeys").spec(apispec.DataService).Result(), "apiKeys")
}
