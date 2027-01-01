package provider

import (
	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

const mspDeprecation = "The MSP API is deprecated as of October 15, 2024, and will be removed in the future. Migrate to the Partner Management API in TiDB Cloud Partner."

func dataSourceDefinitions() []*dataSourceDefinition {
	var all []*dataSourceDefinition
	for _, definitions := range [][]*dataSourceDefinition{
		v1betaDataSources(), iamDataSources(), serverlessDataSources(), dedicatedDataSources(),
		tidbDataSources(), dataServiceDataSources(), billingDataSources(), mspDataSources(),
	} {
		all = append(all, definitions...)
	}
	return all
}

func v1betaDataSources() []*dataSourceDefinition {
	definitions := []*dataSourceDefinition{
		{name: "projects", description: "Lists the projects that the API key can access.", read: get(v1betaProjects), list: "projects", listKey: "items"},
		{name: "project_aws_cmek", description: "Lists the AWS customer-managed encryption keys (CMEK) of a project.", read: get(v1betaProject + "/aws-cmek"), list: "specs", listKey: "items"},
		{name: "v1beta_provider_regions", description: "Lists the cloud providers, regions and available specifications for clusters of the v1beta API.", read: get("/api/v1beta/clusters/provider/regions"), list: "regions", listKey: "items"},
		{name: "v1beta_clusters", description: "Lists the clusters of a project with the v1beta API.", read: get(v1betaProject + "/clusters"), list: "clusters", listKey: "items"},
		{name: "v1beta_cluster", description: "Gets a cluster with the v1beta API.", read: get(v1betaCluster), adjust: without("id")},
		{name: "v1beta_backups", description: "Lists the backups of a cluster with the v1beta API.", read: get(v1betaCluster + "/backups"), list: "backups", listKey: "items"},
		{name: "v1beta_backup", description: "Gets a backup of a cluster with the v1beta API.", read: get(v1betaCluster + "/backups/{backup_id}"), adjust: without("id")},
		{name: "v1beta_restores", description: "Lists the restore tasks of a project with the v1beta API.", read: get(v1betaProject + "/restores"), list: "restores", listKey: "items"},
		{name: "v1beta_restore", description: "Gets a restore task with the v1beta API.", read: get(v1betaProject + "/restores/{restore_id}"), adjust: without("id")},
		{name: "v1beta_private_endpoint_service", description: "Gets the private endpoint service of a cluster with the v1beta API.", read: get(v1betaCluster + "/private_endpoint_service"), result: "private_endpoint_service"},
		{name: "v1beta_private_endpoints", description: "Lists the private endpoints of a cluster with the v1beta API.", read: get(v1betaCluster + "/private_endpoints"), list: "endpoints", listKey: "endpoints"},
		{name: "v1beta_project_private_endpoints", description: "Lists the private endpoints of all clusters of a project with the v1beta API.", read: get(v1betaProject + "/private_endpoints"), list: "endpoints", listKey: "endpoints"},
	}
	return inService(apispec.V1Beta, definitions)
}

func iamDataSources() []*dataSourceDefinition {
	return inService(apispec.IAM, []*dataSourceDefinition{
		{name: "api_keys", description: "Lists API keys.", read: get("/apikeys"), list: "api_keys", listKey: "apiKeys", adjust: without("secret_key")},
		{name: "api_key", description: "Gets an API key. The API does not return the secret key.", read: get("/apikeys/{accessKey}"), adjust: without("secret_key")},
		{name: "members", description: "Lists the members of an organization.", read: get("/members"), list: "members", listKey: "users"},
		{name: "audit_logs", description: "Lists the console audit logs of an organization.", read: get("/auditLogs"), list: "audit_logs", listKey: "auditLogs"},
	})
}

func serverlessDataSources() []*dataSourceDefinition {
	full := map[string]string{"view": "FULL"}
	return inService(apispec.Serverless, []*dataSourceDefinition{
		{name: "serverless_regions", description: "Lists the regions for TiDB Cloud Starter and Essential instances.", read: get("/regions"), list: "regions", listKey: "regions"},
		{name: "serverless_clusters", description: "Lists TiDB Cloud Starter and Essential instances.", read: get("/clusters"), list: "clusters", listKey: "clusters", adjust: without("root_password")},
		{name: "serverless_cluster", description: "Gets a TiDB Cloud Starter or Essential instance.", read: get("/clusters/{clusterId}"), query: full, adjust: without("root_password")},
		{name: "serverless_branches", description: "Lists the branches of a TiDB Cloud Starter or Essential instance.", read: get("/clusters/{clusterId}/branches"), list: "branches", listKey: "branches"},
		{name: "serverless_branch", description: "Gets a branch of a TiDB Cloud Starter or Essential instance.", read: get("/clusters/{clusterId}/branches/{branchId}"), query: full},
		{name: "serverless_exports", description: "Lists the export tasks of a TiDB Cloud Starter or Essential instance.", read: get("/clusters/{clusterId}/exports"), list: "exports", listKey: "exports"},
		{name: "serverless_export", description: "Gets an export task of a TiDB Cloud Starter or Essential instance.", read: get("/clusters/{clusterId}/exports/{exportId}")},
		{name: "serverless_imports", description: "Lists the import tasks of a TiDB Cloud Starter or Essential instance.", read: get("/clusters/{clusterId}/imports"), list: "imports", listKey: "imports"},
		{name: "serverless_import", description: "Gets an import task of a TiDB Cloud Starter or Essential instance.", read: get("/clusters/{clusterId}/imports/{id}"), rename: map[string]string{"id": "import_id"}},
	})
}

func dedicatedDataSources() []*dataSourceDefinition {
	const (
		nodeGroup        = "/clusters/{clusterId}/tidbNodeGroups/{tidbNodeGroupId}"
		privateEndpoints = nodeGroup + "/privateEndpointConnections"
	)
	return inService(apispec.Dedicated, []*dataSourceDefinition{
		{name: "dedicated_cloud_providers", description: "Lists the cloud providers for TiDB Cloud Dedicated clusters.", read: get("/regions:showCloudProviders")},
		{name: "dedicated_regions", description: "Lists the regions for TiDB Cloud Dedicated clusters.", read: get("/regions"), list: "regions", listKey: "regions"},
		{name: "dedicated_region", description: "Gets a region for TiDB Cloud Dedicated clusters.", read: get("/regions/{regionId}")},
		{name: "dedicated_node_specs", description: "Lists the node specifications in a region for TiDB Cloud Dedicated clusters.", read: get("/regions/{regionId}/nodeSpecs"), list: "node_specs", listKey: "nodeSpecs"},
		{name: "dedicated_node_spec", description: "Gets a node specification for TiDB Cloud Dedicated clusters.", read: get("/regions/{regionId}/componentTypes/{componentType}/nodeSpecs/{nodeSpecKey}")},
		{name: "dedicated_node_quota", description: "Gets the maximum number of nodes of TiDB Cloud Dedicated clusters in an organization.", read: get("/clusters:showNodeQuota")},
		{name: "dedicated_clusters", description: "Lists TiDB Cloud Dedicated clusters.", read: get("/clusters"), list: "clusters", listKey: "clusters", adjust: without("root_password")},
		{name: "dedicated_cluster", description: "Gets a TiDB Cloud Dedicated cluster.", read: get("/clusters/{clusterId}"), adjust: without("root_password")},
		{name: "dedicated_log_redaction_policy", description: "Gets the log redaction policy of a TiDB Cloud Dedicated cluster.", read: get("/clusters/{clusterId}/logRedactionPolicy")},
		{name: "dedicated_private_link_service", description: "Gets the private link service of a TiDB node group of a TiDB Cloud Dedicated cluster.", read: get(nodeGroup + "/privateLinkService")},
		{name: "dedicated_private_endpoint_connections", description: "Lists the private endpoint connections of a TiDB node group of a TiDB Cloud Dedicated cluster. Set `cluster_id` and `tidb_node_group_id` to `-` to list the connections of all clusters of a project.", read: get(privateEndpoints), list: "private_endpoint_connections", listKey: "privateEndpointConnections"},
		{name: "dedicated_private_endpoint_connection", description: "Gets a private endpoint connection of a TiDB Cloud Dedicated cluster.", read: get(privateEndpoints + "/{privateEndpointConnectionId}")},
		{name: "dedicated_imports", description: "Lists the import tasks of a TiDB Cloud Dedicated cluster.", read: get("/clusters/{clusterId}/imports"), list: "imports", listKey: "imports"},
		{name: "dedicated_import", description: "Gets an import task of a TiDB Cloud Dedicated cluster.", read: get("/clusters/{clusterId}/imports/{importId}")},
		{
			name: "dedicated_integrations", description: "Lists the metrics integrations of a TiDB Cloud Dedicated cluster.",
			read: get("/clusters/{clusterId}/integrations"), list: "integrations", listKey: "items",
			adjust: func(as attributes) attributes {
				as.get("prometheus.key").sensitive = true
				return as
			},
		},
		{name: "dedicated_changefeed_rcus", description: "Lists the capacities for changefeeds of TiDB Cloud Dedicated clusters.", read: get("/changefeedRCUs"), list: "rcus", listKey: "rcus"},
		{name: "dedicated_changefeeds", description: "Lists the changefeeds of a TiDB Cloud Dedicated cluster.", read: get("/changefeeds"), list: "changefeeds", listKey: "changefeeds"},
		{name: "dedicated_changefeed", description: "Gets a changefeed of a TiDB Cloud Dedicated cluster.", read: get("/changefeeds/{changefeedId}"), query: map[string]string{"invalidateCache": "true"}, adjust: without("id")},
	})
}

func tidbDataSources() []*dataSourceDefinition {
	return inService(apispec.Premium, []*dataSourceDefinition{
		{name: "tidb_regions", description: "Lists the regions for TiDB Cloud Premium and Essential instances of the v1beta2 API.", read: get("/regions"), list: "regions", listKey: "regions"},
		{name: "tidbs", description: "Lists TiDB Cloud Premium and Essential instances of the v1beta2 API.", read: get("/tidbs"), list: "tidbs", listKey: "tidbs", adjust: without("root_password")},
		{name: "tidb", description: "Gets a TiDB Cloud Premium or Essential instance of the v1beta2 API.", read: get("/tidbs/{tidbId}"), adjust: without("root_password")},
		{name: "tidb_cloud_provider_info", description: "Gets the account of the cloud provider that TiDB Cloud uses for an instance. Use it to grant the instance access to your resources.", read: get("/tidbs/{tidbId}/cloudProviderInfo")},
		{name: "tidb_ca_certificate", description: "Gets the URL of the CA certificate for connections to an instance.", read: get("/tidbs/{tidbId}/caCertificateUrl")},
		{name: "tidb_restore_status", description: "Gets the progress of the restore of an instance.", read: get("/tidbs/{tidbId}:getRestoreStatus")},
		{name: "tidb_backups", description: "Lists the backups of a TiDB Cloud Premium or Essential instance.", read: get("/tidbs/{tidbId}/backups"), list: "backups", listKey: "backups"},
		{name: "tidb_organization_backups", description: "Lists the backups of all TiDB Cloud Premium and Essential instances in an organization, including those of deleted instances.", read: get("/backups"), list: "backups", listKey: "backups"},
		{name: "tidb_changefeed_ccus", description: "Lists the capacities for changefeeds of TiDB Cloud Premium and Essential instances.", read: get("/changefeeds:listCCUs"), list: "ccus", listKey: "ccus"},
		{name: "tidb_changefeeds", description: "Lists the changefeeds of a TiDB Cloud Premium or Essential instance.", read: get("/changefeeds"), list: "changefeeds", listKey: "changefeeds"},
		{name: "tidb_changefeed", description: "Gets a changefeed of a TiDB Cloud Premium or Essential instance.", read: get("/changefeeds/{changefeedId}"), query: map[string]string{"invalidateCache": "true"}, adjust: without("id")},
	})
}

func dataServiceDataSources() []*dataSourceDefinition {
	return inService(apispec.DataService, []*dataSourceDefinition{
		{name: "data_apps", description: "Lists the Data Apps of a project.", read: get(dataApps), list: "data_apps", listKey: "dataApps"},
		{name: "data_app", description: "Gets a Data App.", read: get(dataApp)},
		{name: "data_app_data_sources", description: "Lists the clusters that are linked to a Data App.", read: get(dataApp + "/dataSources"), list: "data_sources", listKey: "dataSources"},
		{name: "data_app_data_source", description: "Gets a cluster that is linked to a Data App.", read: get(dataApp + "/dataSources/{clusterId}")},
		{name: "data_app_endpoints", description: "Lists the endpoints of a Data App. The `endpoint_id` is the last part of the `name`.", read: get(dataApp + "/endpoints"), list: "endpoints", listKey: "endpoints"},
		{name: "data_app_endpoint", description: "Gets an endpoint of a Data App.", read: get(dataAppEndpoint).at(dataAppEndpointURL)},
		{name: "data_app_api_keys", description: "Lists the API keys of a Data App.", read: get(dataApp + "/apiKeys"), list: "api_keys", listKey: "apiKeys", adjust: without("private_key")},
		{name: "data_app_api_key", description: "Gets an API key of a Data App. The API does not return the private key.", read: get(dataApp + "/apiKeys/{apiKeyId}"), responseFields: dataAppAPIKeyFields, adjust: without("private_key")},
		{name: "data_app_deployments", description: "Lists the deployments of a Data App.", read: get(dataApp + "/deployments"), list: "deployments", listKey: "deployments"},
		{name: "data_app_deployment", description: "Gets a deployment of a Data App.", read: get(dataApp + "/deployments/{deploymentId}")},
		{name: "data_app_system_endpoint_config", description: "Gets the configuration of the system endpoints of a Data App.", read: get(dataApp + "/systemEndpointConfig")},
		{name: "data_app_chat2query_settings", description: "Gets the settings of a Chat2Query Data App.", read: get(dataApp + "/chat2querySettings"), adjust: without("llm_api_key")},
		{name: "data_app_api_spec", description: "Gets the OpenAPI specification of the endpoints of a Data App.", read: get(dataApp + "/apiSpec")},
	})
}

func billingDataSources() []*dataSourceDefinition {
	return inService(apispec.Billing, []*dataSourceDefinition{
		{name: "billing_bill", description: "Gets the bill of an organization for a month. Bills are available for up to 6 months prior to the current month.", read: get("/bills/{billedMonth}")},
		{name: "billing_bill_details", description: "Gets the bill of an organization for a month with the daily usage.", read: get("/billsDetails/{billedMonth}"), list: "details", listKey: "details"},
		{name: "billing_cost_explorer", description: "Queries the usage of an organization with the cost explorer.", read: post("/billsCostExplorer")},
		{name: "billing_cost_explorer_args", description: "Gets the services, cloud providers, projects and clusters for queries of the cost explorer.", read: get("/billsCostExplorer/args")},
	})
}

func mspDataSources() []*dataSourceDefinition {
	definitions := []*dataSourceDefinition{
		{name: "msp_bill", description: "Gets the bill of a managed service provider (MSP) for a month.", read: get("/bills/{billedMonth}")},
		{name: "msp_credits", description: "Lists the credits of a managed service provider (MSP).", read: get("/credits"), list: "credits"},
		{name: "msp_discounts", description: "Lists the discounts of a managed service provider (MSP).", read: get("/discounts/"), list: "discounts"},
		{name: "msp_customers", description: "Lists the customers of a managed service provider (MSP).", read: get("/mspCustomers"), list: "customers", listKey: "mspCustomers"},
		{name: "msp_customer", description: "Gets a customer of a managed service provider (MSP).", read: get("/mspCustomers/{customerOrgId}")},
		{name: "msp_customer_bill", description: "Gets the bill of a customer of a managed service provider (MSP) for a month.", read: get("/mspCustomerBills/{billedMonth}/mspCustomers/{mspCustomerId}")},
	}
	for _, definition := range definitions {
		definition.deprecation = mspDeprecation
	}
	return inService(apispec.MSP, definitions)
}

func inService(service apispec.Service, definitions []*dataSourceDefinition) []*dataSourceDefinition {
	for _, definition := range definitions {
		definition.service = service
	}
	return definitions
}
