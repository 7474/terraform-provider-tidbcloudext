// Package provider implements the Terraform provider for the TiDB Cloud API.
//
// Resources, data sources and actions are definitions in terms of the
// operations of the API (resources_*.go, data_sources.go and actions.go). Their
// schemas follow from the OpenAPI documents in internal/apispec, and generic
// implementations (resource.go, data_source.go and action.go) do the rest.
package provider

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
	"github.com/7474/terraform-provider-tidbcloudext/internal/client"
)

const (
	publicKeyVariable  = "TIDBCLOUD_PUBLIC_KEY"
	privateKeyVariable = "TIDBCLOUD_PRIVATE_KEY"
)

type tidbcloudProvider struct {
	version      string
	pollInterval time.Duration
	retryWaitMax time.Duration
}

var (
	_ provider.ProviderWithActions            = &tidbcloudProvider{}
	_ provider.ProviderWithEphemeralResources = &tidbcloudProvider{}
)

// New returns the provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		// The API allows 100 requests per minute for each API key.
		return &tidbcloudProvider{version: version, pollInterval: 10 * time.Second, retryWaitMax: 30 * time.Second}
	}
}

type providerModel struct {
	PublicKey  types.String            `tfsdk:"public_key"`
	PrivateKey types.String            `tfsdk:"private_key"`
	Endpoints  map[string]types.String `tfsdk:"endpoints"`
}

func (p *tidbcloudProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "tidbcloudext"
	resp.Version = p.version
}

func (p *tidbcloudProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages [TiDB Cloud](https://www.pingcap.com/tidb-cloud/) with the [TiDB Cloud API](https://docs.pingcap.com/api/tidb-cloud-api-overview/). This is an unofficial provider that is not affiliated with PingCAP.\n\n" + secretsOverview(),
		Attributes: map[string]schema.Attribute{
			"public_key": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The public key of a TiDB Cloud API key. Despite its name, it is not a cryptographic key, but in effect the user name for the API. Defaults to the environment variable `" + publicKeyVariable + "`.",
			},
			"private_key": schema.StringAttribute{
				Optional: true, Sensitive: true,
				MarkdownDescription: "The private key of a TiDB Cloud API key, which is in effect the password for the API. Defaults to the environment variable `" + privateKeyVariable + "`. **Warning:** Do not write this value in the configuration. Use the environment variable or a sensitive variable.",
			},
			"endpoints": schema.MapAttribute{
				Optional: true, ElementType: types.StringType,
				MarkdownDescription: "Base URLs that replace those of the API, for tests. The keys are `v1beta`, `iam`, `dedicated`, `serverless`, `billing`, `dataservice`, `msp` and `premium`.",
			},
		},
	}
}

func (p *tidbcloudProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var model providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	publicKey := credential(model.PublicKey, "public_key", publicKeyVariable, &resp.Diagnostics)
	privateKey := credential(model.PrivateKey, "private_key", privateKeyVariable, &resp.Diagnostics)

	endpoints := map[apispec.Service]string{}
	for name, value := range model.Endpoints {
		if apispec.Get(apispec.Service(name)) == nil {
			resp.Diagnostics.AddAttributeError(path.Root("endpoints").AtMapKey(name), "Unknown service", fmt.Sprintf("The TiDB Cloud API has no service %q.", name))
			continue
		}
		if value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("endpoints").AtMapKey(name), "Unknown endpoint", "The endpoint must be known to configure the provider.")
			continue
		}
		endpoints[apispec.Service(name)] = value.ValueString()
	}
	if resp.Diagnostics.HasError() {
		return
	}

	c, err := client.New(client.Config{
		PublicKey:    publicKey,
		PrivateKey:   privateKey,
		UserAgent:    "terraform-provider-tidbcloudext/" + p.version,
		Endpoints:    endpoints,
		MaxRetries:   8,
		RetryWaitMax: p.retryWaitMax,
		RetryWaitMin: min(time.Second, p.retryWaitMax),
	})
	if err != nil {
		resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
		return
	}
	data := &api{client: c, pollInterval: p.pollInterval}
	resp.ResourceData = data
	resp.DataSourceData = data
	resp.ActionData = data
	resp.EphemeralResourceData = data
}

func credential(value types.String, name, variable string, diags *diag.Diagnostics) string {
	if value.IsUnknown() {
		diags.AddAttributeError(path.Root(name), "Unknown credential",
			fmt.Sprintf("The value of %s must be known to configure the provider. Set it statically, apply its source first, or use the environment variable %s.", name, variable))
		return ""
	}
	result := value.ValueString()
	if value.IsNull() {
		result = os.Getenv(variable)
	}
	if result == "" {
		diags.AddAttributeError(path.Root(name), "Missing credential",
			fmt.Sprintf("Set %s in the configuration of the provider, or the environment variable %s. API keys are managed at https://tidbcloud.com/org-settings/api-keys.", name, variable))
	}
	return result
}

// configuredAPI returns the data that Configure provides. It is nil while
// Terraform validates a configuration.
func configuredAPI(data any, diags *diag.Diagnostics) *api {
	if data == nil {
		return nil
	}
	result, ok := data.(*api)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("This is a bug in the provider: got %T.", data))
	}
	return result
}

// describe adds a warning about secrets and a link to the API reference to a
// description.
func describe(description string, service apispec.Service, as attributes, kind schemaKind) string {
	if warning := secretsWarning(as, kind); warning != "" {
		description += "\n\n" + warning
	}
	for _, source := range apispec.Sources() {
		if source.Service == service {
			return description + "\n\nSee the [API reference](" + source.Reference + ")."
		}
	}
	return description
}

func resourceDefinitions() []*resourceDefinition {
	var all []*resourceDefinition
	for _, definitions := range [][]*resourceDefinition{
		v1betaResources(), iamResources(), serverlessResources(), dedicatedResources(), tidbResources(), dataServiceResources(),
	} {
		all = append(all, definitions...)
	}
	return all
}

func (p *tidbcloudProvider) Resources(context.Context) []func() resource.Resource {
	var all []func() resource.Resource
	for _, definition := range resourceDefinitions() {
		all = append(all, newResource(definition))
	}
	return all
}

func (p *tidbcloudProvider) DataSources(context.Context) []func() datasource.DataSource {
	var all []func() datasource.DataSource
	for _, definition := range dataSourceDefinitions() {
		all = append(all, newDataSource(definition))
	}
	return all
}

func (p *tidbcloudProvider) Actions(context.Context) []func() action.Action {
	var all []func() action.Action
	for _, definition := range actionDefinitions() {
		all = append(all, newAction(definition))
	}
	return all
}

func (p *tidbcloudProvider) EphemeralResources(context.Context) []func() ephemeral.EphemeralResource {
	var all []func() ephemeral.EphemeralResource
	for _, definition := range ephemeralDefinitions() {
		all = append(all, newEphemeralResource(definition))
	}
	return all
}
