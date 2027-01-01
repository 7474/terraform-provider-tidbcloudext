package provider

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
	"github.com/7474/terraform-provider-tidbcloudext/internal/client"
)

// resourceDefinition describes a resource in terms of the operations of the
// API. The schema follows from the messages of these operations.
type resourceDefinition struct {
	// name is the type name without the prefix of the provider.
	name        string
	description string
	deprecation string
	service     apispec.Service

	// ids are the attributes that identify the object. They are the import ID.
	ids []string
	// rename maps path parameters to attributes.
	rename map[string]string

	create *operation
	// createField is the field of the request body that holds the object.
	createField string
	// createResult is the field of the response that holds the object.
	createResult string

	read       *operation
	readResult string
	// readList reads the object from a list, for objects that cannot be read
	// on their own. It is the name of the list in the response.
	readList string
	// idField is the field of the response that holds the last of ids, if its
	// name differs.
	idField string
	// responseFields replaces the documented fields of the response.
	responseFields func() []apispec.Field
	// readQuery are constant query parameters.
	readQuery map[string]string
	// readFilter maps query parameters to the attributes that limit the list.
	readFilter map[string]string

	// update changes the fields of its request body in place. Without an update
	// operation, all changes require a new resource.
	update *operation
	// updateAll sends all configured fields instead of only those that changed.
	updateAll bool
	// resetPassword changes the root password.
	resetPassword *operation

	// delete is nil if the API cannot delete the object.
	delete *operation
	// cancel stops a task that cannot be deleted or is still running.
	cancel *operation

	// others are further operations that the functions below use.
	others []*operation

	// check tells when the object is ready.
	check *stateCheck
	// checkOptional makes waiting a choice of the user.
	checkOptional bool
	// timeout is the default timeout of all operations.
	timeout time.Duration

	// task marks an object that is the record of a task. Its arguments are not
	// refreshed, because a difference must not start the task again.
	task bool

	// adjust changes the derived attributes.
	adjust func(attributes) attributes
	// inPlace are attributes that other operations than update change in place.
	inPlace []string
	// normalize changes a response to match the attributes.
	normalize func(response, prior object) object
	// buildCreate changes the body of the create request.
	buildCreate func(body, config object) object
	// customCreate replaces the create request.
	customCreate func(ctx context.Context, c *resourceCall, body object) (object, error)
	// customUpdate replaces the update request.
	customUpdate func(ctx context.Context, c *resourceCall) error
	// customDelete replaces the delete request.
	customDelete func(ctx context.Context, c *resourceCall) error
}

const waitForCompletion = "wait_for_completion"

// operations returns all operations that the resource uses.
func (d *resourceDefinition) operations() []*operation {
	all := append([]*operation{d.create, d.read, d.update, d.resetPassword, d.delete, d.cancel}, d.others...)
	return slices.DeleteFunc(all, func(o *operation) bool { return o == nil })
}

func fieldNamed(fields []apispec.Field, json string) []apispec.Field {
	for _, f := range fields {
		if f.JSON == json {
			if f.Elem != nil {
				return f.Elem.Fields
			}
			return f.Fields
		}
	}
	panic(fmt.Sprintf("field %s does not exist", json))
}

func (d *resourceDefinition) createFields() []apispec.Field {
	fields := d.create.spec(d.service).Body()
	if d.createField != "" {
		fields = fieldNamed(fields, d.createField)
	}
	return fields
}

func (d *resourceDefinition) readFields() []apispec.Field {
	if d.responseFields != nil {
		return d.responseFields()
	}
	fields := d.read.spec(d.service).Result()
	switch {
	case d.readList != "":
		fields = fieldNamed(fields, d.readList)
	case d.readResult != "":
		fields = fieldNamed(fields, d.readResult)
	}
	return fields
}

func (d *resourceDefinition) attributes() attributes {
	as := combine(d.createFields(), d.readFields())

	// The parents of the object are in the path of the operations.
	for _, name := range d.create.pathNames(d.rename) {
		if as.has(name) {
			as = as.without(name)
		}
		as = append(as, pathAttribute(d.create.spec(d.service), name, d.rename))
	}
	for i, name := range d.ids {
		if !as.has(name) {
			field := apispec.Field{Name: name, JSON: name, Kind: apispec.String, Description: fmt.Sprintf("The ID of the %s.", strings.ReplaceAll(strings.TrimSuffix(name, "_id"), "_", " "))}
			if i == len(d.ids)-1 && d.idField != "" {
				field.JSON = d.idField
			}
			as = append(as, &attribute{Field: field, computed: true, inResponse: true, stable: true})
		}
	}
	if d.adjust != nil {
		as = d.adjust(as)
	}

	updatable := slices.Clone(d.inPlace)
	if d.resetPassword != nil {
		updatable = append(updatable, "root_password")
	}
	var updateFields []apispec.Field
	if d.update != nil {
		updateFields = d.update.spec(d.service).Body()
	}
	as.markForceNew(updateFields, updatable)
	as = withWriteOnly(as)

	if d.check != nil && d.checkOptional {
		as = append(as, &attribute{
			Field: apispec.Field{
				Name: waitForCompletion, Kind: apispec.Bool,
				Description: "Whether to wait until the task is complete, and to fail if the task fails. By default, the task continues in the background.",
			},
			optional: true, local: true,
		})
	}
	if d.timeout > 0 {
		as = append(as, d.timeoutsAttribute())
	}
	return as
}

func (d *resourceDefinition) timeoutsAttribute() *attribute {
	timeouts := &attribute{
		Field:    apispec.Field{Name: "timeouts", Kind: apispec.Object, Description: "The time to wait for the completion of operations."},
		optional: true, local: true,
	}
	names := []string{"create"}
	if d.update != nil || d.customUpdate != nil {
		names = append(names, "update")
	}
	if d.delete != nil || d.customDelete != nil {
		names = append(names, "delete")
	}
	for _, name := range names {
		timeouts.fields = append(timeouts.fields, &attribute{
			Field: apispec.Field{
				Name: name, Kind: apispec.String,
				Description: fmt.Sprintf("The timeout of the %s operation, such as `30m` or `2h`. Defaults to `%s`.", name, formatDuration(d.timeout)),
			},
			optional: true, local: true, duration: true,
		})
	}
	return timeouts
}

func formatDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return fmt.Sprintf("%dm", d/time.Minute)
}

// pathAttribute returns the argument for a parameter of the path.
func pathAttribute(spec *apispec.Operation, name string, rename map[string]string) *attribute {
	field := apispec.Field{Name: name, Kind: apispec.String}
	for _, p := range spec.Params("path") {
		if p.Name == name || rename[p.Name] == name {
			field = p
			field.Name = name
			field.Kind = apispec.String
		}
	}
	return &attribute{Field: field, required: true}
}

// genericResource implements a resource from its definition.
type genericResource struct {
	definition *resourceDefinition
	attributes func() attributes
	api        *api
}

var (
	_ resource.ResourceWithConfigure   = &genericResource{}
	_ resource.ResourceWithModifyPlan  = &genericResource{}
	_ resource.ResourceWithImportState = &genericResource{}
	_ resource.ResourceWithIdentity    = &genericResource{}
)

func newResource(definition *resourceDefinition) func() resource.Resource {
	derive := sync.OnceValue(func() attributes { return warnSecrets(definition.attributes(), resourceSchema) })
	return func() resource.Resource { return &genericResource{definition: definition, attributes: derive} }
}

func (r *genericResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.definition.name
}

func (r *genericResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: describe(r.definition.description, r.definition.service, r.attributes(), resourceSchema),
		DeprecationMessage:  r.definition.deprecation,
		Attributes:          resourceAttributes(r.attributes()),
	}
}

func (r *genericResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	identity := map[string]identityschema.Attribute{}
	for _, name := range r.definition.ids {
		identity[name] = identityschema.StringAttribute{RequiredForImport: true, Description: r.attributes().get(name).Description}
	}
	resp.IdentitySchema = identityschema.Schema{Attributes: identity}
}

func (r *genericResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configuredAPI(req.ProviderData, &resp.Diagnostics)
}

// resourceCall is the state of an operation on a resource.
type resourceCall struct {
	*genericResource
	// config has the values of the configuration, including write-only values.
	config object
	plan   object
	state  object
	// ids has the values of the path parameters.
	ids object
}

func (c *resourceCall) call(ctx context.Context, o *operation, body any) (object, error) {
	return c.api.call(ctx, c.definition.service, o, c.definition.rename, c.ids, nil, body)
}

// changed reports whether the configuration asks for a change of an attribute.
func (c *resourceCall) changed(name string) bool {
	for _, n := range []string{name, name + writeOnlyVersionSuffix} {
		if as := c.attributes(); as.has(n) && as.get(n).differs(c.config[n], c.state[n]) {
			return true
		}
	}
	return false
}

// readObject returns the object, or an error for which client.IsNotFound is
// true.
func (c *resourceCall) readObject(ctx context.Context) (object, error) {
	d := c.definition
	query := map[string][]string{}
	for k, v := range d.readQuery {
		query[k] = []string{v}
	}
	notFound := &client.Error{Method: http.MethodGet, URL: d.read.path, StatusCode: http.StatusNotFound}

	var response object
	if d.readList == "" {
		result, err := c.api.call(ctx, d.service, d.read, d.rename, c.ids, query, nil)
		if err != nil {
			return nil, err
		}
		response = result
		if d.readResult != "" {
			response, _ = result[d.readResult].(object)
		}
		if response == nil {
			return nil, notFound
		}
	} else {
		for parameter, name := range d.readFilter {
			for _, values := range []object{c.ids, c.state, c.plan} {
				if v, ok := values[name].(string); ok && v != "" {
					query[parameter] = []string{v}
					break
				}
			}
		}
		elements, err := c.api.list(ctx, d.service, d.read, d.rename, c.ids, query, d.readList)
		if err != nil {
			return nil, err
		}
		id := c.ids[d.ids[len(d.ids)-1]]
		for _, element := range elements {
			if candidate, ok := element.(object); ok && stringify(candidate[d.idField]) == id {
				response = candidate
				break
			}
		}
		if response == nil {
			return nil, notFound
		}
	}
	if d.normalize != nil {
		prior := c.state
		if c.plan != nil {
			prior = c.plan
		}
		response = d.normalize(response, prior)
	}
	return response, nil
}

// waitReady waits until the object is ready, if this applies, and returns it.
func (c *resourceCall) waitReady(ctx context.Context) (object, error) {
	d := c.definition
	if d.check != nil && (!d.checkOptional || c.config[waitForCompletion] == true) {
		return c.api.wait(ctx, d.check, c.readObject, nil)
	}
	// Tolerate that a new object is not visible immediately.
	for attempt := 0; ; attempt++ {
		response, err := c.readObject(ctx)
		if !client.IsNotFound(err) || attempt >= notFoundGrace {
			return response, err
		}
		if err := c.api.sleep(ctx); err != nil {
			return nil, err
		}
	}
}

func (c *resourceCall) withTimeout(ctx context.Context, name string, values object) (context.Context, context.CancelFunc) {
	timeout := c.definition.timeout
	if timeout == 0 {
		timeout = 20 * time.Minute
	}
	if timeouts, ok := values["timeouts"].(object); ok {
		if text, ok := timeouts[name].(string); ok {
			if d, err := time.ParseDuration(text); err == nil {
				timeout = d
			}
		}
	}
	return context.WithTimeout(ctx, timeout)
}

// idValues returns the identifying values of an object.
func (c *resourceCall) idValues(sources ...object) object {
	ids := object{}
	names := slices.Concat(c.definition.create.pathNames(c.definition.rename), c.definition.ids)
	for _, name := range names {
		for _, source := range sources {
			if v, ok := source[name].(string); ok && v != "" {
				ids[name] = v
				break
			}
		}
	}
	return ids
}

func (r *genericResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	c := &resourceCall{genericResource: r}
	c.config = r.values(req.Config.Raw, &resp.Diagnostics)
	c.plan = r.values(req.Plan.Raw, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	d := r.definition
	ctx, cancel := c.withTimeout(ctx, "create", c.config)
	defer cancel()
	c.ids = c.idValues(c.plan)

	body := encode(d.createFields(), c.config)
	if d.buildCreate != nil {
		body = d.buildCreate(body, c.config)
	}
	created, err := c.sendCreate(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create "+d.name, err.Error())
		return
	}

	// Store the identity before anything else can fail, so that the object is
	// not lost.
	state := r.attributes().apply(c.plan, created)
	c.ids = c.idValues(c.plan, state)
	r.save(ctx, state, &resp.State, resp.Identity, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	response, err := c.waitReady(ctx)
	if response != nil {
		r.save(ctx, r.attributes().apply(c.plan, r.withCreateSecrets(response, created)), &resp.State, resp.Identity, &resp.Diagnostics)
	}
	if err != nil {
		resp.Diagnostics.AddError("The new "+d.name+" is not ready", err.Error())
	}
}

func (c *resourceCall) sendCreate(ctx context.Context, body object) (object, error) {
	d := c.definition
	var created object
	var err error
	if d.customCreate != nil {
		created, err = d.customCreate(ctx, c, body)
	} else {
		if d.createField != "" {
			body = object{d.createField: body}
		}
		var payload any = body
		if !d.create.spec(d.service).HasBody() {
			payload = nil
		}
		created, err = c.call(ctx, d.create, payload)
		if d.createResult != "" {
			created, _ = created[d.createResult].(object)
		}
	}
	if err != nil {
		return nil, err
	}
	if d.normalize != nil && created != nil {
		created = d.normalize(created, c.plan)
	}
	return created, nil
}

// withCreateSecrets adds the secrets that only the create request returns.
func (r *genericResource) withCreateSecrets(response, created object) object {
	for _, a := range r.attributes() {
		if a.secretOutput && created[a.JSON] != nil {
			response[a.JSON] = created[a.JSON]
		}
	}
	return response
}

// importedKey marks a resource in its private state for which the next read
// takes all values from the API.
const importedKey = "imported"

func (r *genericResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	c := &resourceCall{genericResource: r}
	c.state = r.values(req.State.Raw, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	imported, diags := req.Private.GetKey(ctx, importedKey)
	resp.Diagnostics.Append(diags...)
	c.ids = c.idValues(c.state)

	response, err := c.readObject(ctx)
	statePath := ""
	if r.definition.check != nil {
		statePath = r.definition.check.path
	}
	if client.IsNotFound(err) || (err == nil && statePath != "" && slices.Contains(deletedStates, lookup(response, statePath))) {
		if imported != nil {
			resp.Diagnostics.AddError("Cannot import non-existent "+r.definition.name, "The API did not return an object with this ID.")
			return
		}
		// The state has no identity if it is from a Terraform version before
		// 1.12. The framework requires one even for a removed resource.
		setIdentity(ctx, r.definition.ids, c.ids, resp.Identity, &resp.Diagnostics)
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+r.definition.name, err.Error())
		return
	}

	state := r.attributes().refresh(c.state, response, imported != nil)
	for name, value := range c.ids {
		state[name] = value
	}
	if r.definition.task {
		for _, a := range r.attributes() {
			if prior := c.state[a.Name]; a.isInput() && prior != nil {
				state[a.Name] = prior
			}
		}
	}
	r.save(ctx, state, &resp.State, resp.Identity, &resp.Diagnostics)
	if imported != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, nil)...)
	}
}

func (r *genericResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	c := &resourceCall{genericResource: r}
	c.config = r.values(req.Config.Raw, &resp.Diagnostics)
	c.plan = r.values(req.Plan.Raw, &resp.Diagnostics)
	c.state = r.values(req.State.Raw, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	d := r.definition
	ctx, cancel := c.withTimeout(ctx, "update", c.config)
	defer cancel()
	c.ids = c.idValues(c.state)

	err := c.sendUpdate(ctx)
	if err == nil && d.resetPassword != nil && c.changed("root_password") {
		_, err = c.call(ctx, d.resetPassword, encode(d.resetPassword.spec(d.service).Body(), c.config))
	}
	if err != nil {
		// Without a new state, Terraform keeps the prior one. The next refresh
		// detects what was changed.
		resp.Diagnostics.AddError("Unable to update "+d.name, err.Error())
		return
	}
	response, err := c.waitReady(ctx)
	if response != nil {
		r.save(ctx, r.attributes().apply(c.plan, response), &resp.State, resp.Identity, &resp.Diagnostics)
	}
	if err != nil {
		resp.Diagnostics.AddError("The updated "+d.name+" is not ready", err.Error())
	}
}

func (c *resourceCall) sendUpdate(ctx context.Context) error {
	d := c.definition
	if d.customUpdate != nil {
		return d.customUpdate(ctx, c)
	}
	if d.update == nil {
		return nil
	}
	return c.patch(ctx)
}

// patch sends the update request if one of its fields changed.
func (c *resourceCall) patch(ctx context.Context) error {
	fields := c.definition.update.spec(c.definition.service).Body()
	changed := slices.DeleteFunc(slices.Clone(fields), func(f apispec.Field) bool { return !c.changed(f.Name) })
	if len(changed) == 0 {
		return nil
	}
	if !c.definition.updateAll {
		fields = changed
	}
	_, err := c.call(ctx, c.definition.update, encode(fields, c.config))
	return err
}

func (r *genericResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	c := &resourceCall{genericResource: r}
	c.state = r.values(req.State.Raw, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	d := r.definition
	ctx, cancel := c.withTimeout(ctx, "delete", c.state)
	defer cancel()
	c.ids = c.idValues(c.state)

	if d.cancel != nil {
		// The state tells whether the task is still running.
		response, err := c.readObject(ctx)
		if client.IsNotFound(err) {
			return
		}
		if err != nil {
			resp.Diagnostics.AddError("Unable to delete "+d.name, err.Error())
			return
		}
		state := lookup(response, d.check.path)
		if !slices.Contains(d.check.ready, state) && !slices.Contains(d.check.failed, state) {
			if _, err := c.call(ctx, d.cancel, requestBody(d.cancel, d.service)); err != nil && !client.IsNotFound(err) {
				resp.Diagnostics.AddError("Unable to cancel "+d.name, err.Error())
				return
			}
		}
	}

	var err error
	switch {
	case d.customDelete != nil:
		err = d.customDelete(ctx, c)
	case d.delete != nil:
		_, err = c.call(ctx, d.delete, nil)
	case d.task:
		return
	default:
		resp.Diagnostics.AddWarning(
			fmt.Sprintf("The %s still exists in TiDB Cloud", d.name),
			"The TiDB Cloud API has no operation to delete this object. Terraform removes it only from the state.",
		)
		return
	}
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete "+d.name, err.Error())
		return
	}
	statePath := ""
	if d.check != nil {
		statePath = d.check.path
	}
	if err := c.api.waitDeleted(ctx, statePath, c.readObject); err != nil {
		resp.Diagnostics.AddError("Unable to confirm the deletion of "+d.name, err.Error())
	}
}

// requestBody returns an empty body for operations that require one.
func requestBody(o *operation, service apispec.Service) any {
	if o.spec(service).HasBody() {
		return object{}
	}
	return nil
}

func (r *genericResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	as := r.attributes()
	config := r.values(req.Config.Raw, &resp.Diagnostics)
	plan := r.values(req.Plan.Raw, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if req.State.Raw.IsNull() {
		// Show the defaults that the provider sends.
		for _, field := range r.definition.createFields() {
			if value := defaultValue(field); value != nil && field.Required && as.has(field.Name) && plan[field.Name] == any(unknown) && config[field.Name] == nil {
				plan[field.Name] = value
			}
		}
		resp.Plan.Raw = as.toTerraform(plan)
		return
	}

	state := r.values(req.State.Raw, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	result := as.planUpdate(config, plan, state)
	for _, name := range result.immutable {
		resp.Diagnostics.AddAttributeError(path.Root(name), "Attribute cannot be changed",
			fmt.Sprintf("The TiDB Cloud API has no operation to change %s after the creation. Restore the previous value, or replace the resource with the -replace option.", name))
	}
	for _, name := range result.replace {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root(name))
	}
	resp.Plan.Raw = as.toTerraform(result.value)
}

func (r *genericResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ids := r.definition.ids
	values := make([]string, len(ids))
	if req.ID == "" {
		for i, name := range ids {
			resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root(name), &values[i])...)
		}
	} else {
		parts := strings.Split(req.ID, "/")
		if len(parts) != len(ids) || slices.Contains(parts, "") {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("The import ID must have the format %q, got: %q.", importFormat(ids), req.ID))
			return
		}
		values = parts
	}
	for i, name := range ids {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), values[i])...)
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root(name), values[i])...)
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, []byte("true"))...)
}

func importFormat(ids []string) string {
	parts := make([]string, len(ids))
	for i, name := range ids {
		parts[i] = "{" + name + "}"
	}
	return strings.Join(parts, "/")
}

func (r *genericResource) values(raw tftypes.Value, diags *diag.Diagnostics) object {
	values, err := r.attributes().fromTerraform(raw)
	if err != nil {
		diags.AddError("Unexpected value", "This is a bug in the provider: "+err.Error())
	}
	return values
}

func (r *genericResource) save(ctx context.Context, values object, state *tfsdk.State, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics) {
	state.Raw = r.attributes().toTerraform(values)
	setIdentity(ctx, r.definition.ids, values, identity, diags)
}

func setIdentity(ctx context.Context, names []string, values object, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics) {
	if identity == nil {
		return
	}
	for _, name := range names {
		id, _ := values[name].(string)
		if id == "" {
			diags.AddError("Unexpected response", fmt.Sprintf("The API did not return the value of %s.", name))
			return
		}
		diags.Append(identity.SetAttribute(ctx, path.Root(name), id)...)
	}
}
