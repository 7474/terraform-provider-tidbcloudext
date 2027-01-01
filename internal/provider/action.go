package provider

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// actionDefinition describes an action, which is an operation of the API that
// does not manage the lifecycle of an object.
type actionDefinition struct {
	name        string
	description string
	service     apispec.Service

	invoke *operation
	// rename maps path parameters to attributes.
	rename map[string]string

	// read and check wait for the effect of the operation.
	read       *operation
	readResult string
	check      *stateCheck

	// summary describes the response to the user.
	summary func(response object) (message string, err error)
}

const defaultActionTimeout = time.Hour

func (d *actionDefinition) operations() []*operation {
	if d.read != nil {
		return []*operation{d.invoke, d.read}
	}
	return []*operation{d.invoke}
}

func (d *actionDefinition) attributes() attributes {
	spec := d.invoke.spec(d.service)
	var as attributes
	for _, name := range d.invoke.pathNames(d.rename) {
		as = append(as, pathAttribute(spec, name, d.rename))
	}
	as = append(as, inputs(spec.Body())...)
	if d.check != nil {
		as = append(as, &attribute{
			Field: apispec.Field{
				Name: "timeout", Kind: apispec.String,
				Description: fmt.Sprintf("The time to wait for the state `%s`, such as `30m` or `2h`. Defaults to `%s`.", strings.Join(d.check.ready, "` or `"), formatDuration(defaultActionTimeout)),
			},
			optional: true, local: true, duration: true,
		})
	}
	return as
}

// genericAction implements an action from its definition.
type genericAction struct {
	definition *actionDefinition
	attributes func() attributes
	api        *api
}

var _ action.ActionWithConfigure = &genericAction{}

func newAction(definition *actionDefinition) func() action.Action {
	derive := sync.OnceValue(func() attributes { return warnSecrets(definition.attributes(), actionSchema) })
	return func() action.Action { return &genericAction{definition: definition, attributes: derive} }
}

func (a *genericAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + a.definition.name
}

func (a *genericAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: describe(a.definition.description, a.definition.service, a.attributes(), actionSchema),
		Attributes:          actionAttributes(a.attributes()),
	}
}

func (a *genericAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.api = configuredAPI(req.ProviderData, &resp.Diagnostics)
}

func (a *genericAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	d := a.definition
	config, err := a.attributes().fromTerraform(req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected value", "This is a bug in the provider: "+err.Error())
		return
	}
	timeout := defaultActionTimeout
	if text, ok := config["timeout"].(string); ok {
		if configured, err := time.ParseDuration(text); err == nil {
			timeout = configured
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	body := requestBody(d.invoke, d.service)
	if body != nil {
		body = encode(d.invoke.spec(d.service).Body(), config)
	}
	response, err := a.api.call(ctx, d.service, d.invoke, d.rename, config, nil, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to invoke "+d.name, err.Error())
		return
	}
	if d.summary != nil {
		message, err := d.summary(response)
		if err != nil {
			resp.Diagnostics.AddError("The action "+d.name+" failed", err.Error())
			return
		}
		resp.SendProgress(action.InvokeProgressEvent{Message: message})
	}
	if d.check == nil {
		return
	}
	read := func(ctx context.Context) (object, error) {
		response, err := a.api.call(ctx, d.service, d.read, d.rename, config, nil, nil)
		if d.readResult != "" {
			response, _ = response[d.readResult].(object)
		}
		return response, err
	}
	_, err = a.api.wait(ctx, d.check, read, func(state string) {
		resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("The state is %s.", state)})
	})
	if err != nil {
		resp.Diagnostics.AddError("The action "+d.name+" is not complete", err.Error())
	}
}
