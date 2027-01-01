package provider

import (
	"context"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// ephemeralDefinition describes an ephemeral resource in terms of the
// operation that creates its value.
type ephemeralDefinition struct {
	name        string
	description string
	deprecation string
	service     apispec.Service
	open        *operation
}

func (d *ephemeralDefinition) attributes() attributes {
	return outputs(d.open.spec(d.service).Result())
}

// genericEphemeralResource implements an ephemeral resource from its
// definition.
type genericEphemeralResource struct {
	definition *ephemeralDefinition
	attributes func() attributes
	api        *api
}

var _ ephemeral.EphemeralResourceWithConfigure = &genericEphemeralResource{}

func newEphemeralResource(definition *ephemeralDefinition) func() ephemeral.EphemeralResource {
	derive := sync.OnceValue(func() attributes { return warnSecrets(definition.attributes(), ephemeralSchema) })
	return func() ephemeral.EphemeralResource {
		return &genericEphemeralResource{definition: definition, attributes: derive}
	}
}

func (e *genericEphemeralResource) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + e.definition.name
}

func (e *genericEphemeralResource) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: describe(e.definition.description, e.definition.service, e.attributes(), ephemeralSchema),
		DeprecationMessage:  e.definition.deprecation,
		Attributes:          ephemeralAttributes(e.attributes()),
	}
}

func (e *genericEphemeralResource) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.api = configuredAPI(req.ProviderData, &resp.Diagnostics)
}

func (e *genericEphemeralResource) Open(ctx context.Context, _ ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	d := e.definition
	response, err := e.api.call(ctx, d.service, d.open, nil, nil, nil, requestBody(d.open, d.service))
	if err != nil {
		resp.Diagnostics.AddError("Unable to open "+d.name, err.Error())
		return
	}
	result := object{}
	for _, a := range e.attributes() {
		if value := response[a.JSON]; value != nil {
			result[a.Name] = stringify(value)
		}
	}
	resp.Result.Raw = e.attributes().toTerraform(result)
}
