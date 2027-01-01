package provider

import (
	"context"
	"slices"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// dataSourceDefinition describes a data source in terms of an operation of the
// API.
type dataSourceDefinition struct {
	name        string
	description string
	deprecation string
	service     apispec.Service

	read *operation
	// rename maps path and query parameters to attributes.
	rename map[string]string
	// result is the field of the response that holds the object.
	result string
	// responseFields replaces the documented fields of the response.
	responseFields func() []apispec.Field
	// query are constant query parameters.
	query map[string]string

	// list is the attribute for the elements of a list. All pages are read.
	list string
	// listKey is the name of the list in the response. It is empty for a
	// response that is a list itself.
	listKey string

	adjust    func(attributes) attributes
	normalize func(response, prior object) object
}

func (d *dataSourceDefinition) attributes() attributes {
	spec := d.read.spec(d.service)
	var as attributes
	for _, name := range d.read.pathNames(d.rename) {
		as = append(as, pathAttribute(spec, name, d.rename))
	}
	for _, field := range d.queryFields() {
		a := convert(field, inputs)
		a.required, a.optional = field.Required, !field.Required
		as = append(as, a)
	}
	// A query that is too complex for a URL is in the body.
	as = append(as, inputs(spec.Body())...)

	fields := spec.Result()
	switch {
	case d.listKey != "":
		fields = fieldNamed(fields, d.listKey)
	case d.result != "":
		fields = fieldNamed(fields, d.result)
	}
	if d.responseFields != nil {
		fields = d.responseFields()
	}
	results := withoutSecrets(outputs(fields))
	if d.adjust != nil {
		results = d.adjust(results)
	}
	if d.list != "" {
		return append(as, &attribute{
			Field:    apispec.Field{Name: d.list, Kind: apispec.List, Description: "The elements of the list."},
			computed: true, inResponse: true,
			elem: &attribute{Field: apispec.Field{Kind: apispec.Object}, fields: results},
		})
	}
	for _, a := range results {
		if !as.has(a.Name) {
			as = append(as, a)
		}
	}
	return as
}

// queryFields returns the query parameters that are arguments.
func (d *dataSourceDefinition) queryFields() []apispec.Field {
	fields := d.read.spec(d.service).Params("query")
	fields = slices.DeleteFunc(fields, func(f apispec.Field) bool {
		_, constant := d.query[f.JSON]
		return constant || slices.Contains(paginationParameters, f.Name)
	})
	for i, f := range fields {
		if name, ok := d.rename[f.Name]; ok {
			fields[i].Name = name
		}
	}
	return fields
}

// genericDataSource implements a data source from its definition.
type genericDataSource struct {
	definition *dataSourceDefinition
	attributes func() attributes
	api        *api
}

var _ datasource.DataSourceWithConfigure = &genericDataSource{}

func newDataSource(definition *dataSourceDefinition) func() datasource.DataSource {
	derive := sync.OnceValue(func() attributes { return warnSecrets(definition.attributes(), dataSourceSchema) })
	return func() datasource.DataSource { return &genericDataSource{definition: definition, attributes: derive} }
}

func (s *genericDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + s.definition.name
}

func (s *genericDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: describe(s.definition.description, s.definition.service, s.attributes(), dataSourceSchema),
		DeprecationMessage:  s.definition.deprecation,
		Attributes:          dataSourceAttributes(s.attributes()),
	}
}

func (s *genericDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	s.api = configuredAPI(req.ProviderData, &resp.Diagnostics)
}

func (s *genericDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	d := s.definition
	as := s.attributes()
	config, err := as.fromTerraform(req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected value", "This is a bug in the provider: "+err.Error())
		return
	}
	query := queryValues(d.queryFields(), config)
	for k, v := range d.query {
		query.Set(k, v)
	}

	response := object{}
	if d.list != "" {
		elements, err := s.api.list(ctx, d.service, d.read, d.rename, config, query, d.listKey)
		if err != nil {
			resp.Diagnostics.AddError("Unable to read "+d.name, err.Error())
			return
		}
		if d.normalize != nil {
			for i, element := range elements {
				if nested, ok := element.(object); ok {
					elements[i] = d.normalize(nested, nil)
				}
			}
		}
		response[as.get(d.list).JSON] = elements
	} else {
		var body any
		if spec := d.read.spec(d.service); spec.HasBody() {
			body = encode(spec.Body(), config)
		}
		response, err = s.api.call(ctx, d.service, d.read, d.rename, config, query, body)
		if err != nil {
			resp.Diagnostics.AddError("Unable to read "+d.name, err.Error())
			return
		}
		if d.result != "" {
			response, _ = response[d.result].(object)
		}
		if d.normalize != nil {
			response = d.normalize(response, nil)
		}
	}

	state := object{}
	for _, a := range as {
		if a.isInput() {
			state[a.Name] = config[a.Name]
		} else {
			state[a.Name] = a.decode(response[a.JSON])
		}
	}
	resp.State.Raw = as.toTerraform(state)
}
