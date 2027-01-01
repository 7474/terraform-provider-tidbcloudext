package provider

import (
	"fmt"
	"slices"
	"strings"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// attribute is an attribute of a resource, data source or action. It is
// derived from a field of the API and adds how Terraform treats the field.
type attribute struct {
	apispec.Field

	// fields are the attributes of an object.
	fields attributes
	// elem is the element of a list.
	elem *attribute

	required bool
	optional bool
	computed bool

	// sensitive hides the value in the output of Terraform.
	sensitive bool
	// writeOnly marks the variant of a secret that is never stored in the state.
	writeOnly bool
	// local marks an attribute that is not a part of the API.
	local bool
	// forceNew marks an input that the API cannot change in place.
	forceNew bool
	// immutable marks an input that can neither be changed in place, nor is
	// worth the loss of data of a replacement.
	immutable bool
	// stable marks a computed attribute that an update does not change.
	stable bool
	// inResponse indicates that the API returns the value. It is false for
	// secrets, including those that the API returns in a masked form.
	inResponse bool
	// secretOutput marks a secret that the API returns only on creation.
	secretOutput bool
	// clearWhenAbsent indicates that the absence of an input in the response
	// means that it is not set. By default, absent inputs keep their value,
	// because the API may omit, for example, false and empty values.
	clearWhenAbsent bool
	// group names attributes of which the API determines the others when one of
	// them changes.
	group string

	// exactlyOneOf and conflictsWith are names of sibling attributes.
	exactlyOneOf  []string
	conflictsWith []string
	requires      []string
	// warning tells how Terraform stores a secret.
	warning string
	// duration requires a Go duration.
	duration bool
}

type attributes []*attribute

func (a *attribute) isInput() bool { return a.required || a.optional }

// get returns the attribute at a dot-separated path. The paths are constants,
// so that a path that does not exist is a programming error.
func (as attributes) get(path string) *attribute {
	name, rest, nested := strings.Cut(path, ".")
	for _, a := range as {
		if a.Name != name {
			continue
		}
		if !nested {
			return a
		}
		if a.elem != nil {
			return a.elem.fields.get(rest)
		}
		return a.fields.get(rest)
	}
	panic(fmt.Sprintf("attribute %s does not exist", path))
}

func (as attributes) has(name string) bool {
	return slices.ContainsFunc(as, func(a *attribute) bool { return a.Name == name })
}

// without returns the attributes without the named top-level attributes.
func (as attributes) without(names ...string) attributes {
	for _, name := range names {
		as.get(name)
	}
	return slices.DeleteFunc(slices.Clone(as), func(a *attribute) bool { return slices.Contains(names, a.Name) })
}

// walk calls f for all attributes, parents first.
func (as attributes) walk(f func(path string, a *attribute)) { as.walkFrom("", f) }

func (as attributes) walkFrom(prefix string, f func(path string, a *attribute)) {
	for _, a := range as {
		f(prefix+a.Name, a)
		a.fields.walkFrom(prefix+a.Name+".", f)
		if a.elem != nil {
			a.elem.fields.walkFrom(prefix+a.Name+".", f)
		}
	}
}

// secretInputs are the names of the fields that hold secrets in requests.
var secretInputs = []string{
	"root_password", "password", "secret_key", "secret", "sas_token", "service_account_key",
	"basic_auth_password", "llm_api_key", "api_key", "access_key_secret",
}

// secretOutputs are the names of the fields that hold secrets in responses.
var secretOutputs = []string{"secret_key", "private_key", "llm_api_key", "customer_signup_url"}

func isSecret(field apispec.Field, names []string) bool {
	return field.Kind == apispec.String && slices.Contains(names, field.Name)
}

// withoutSecrets removes the secrets from the attributes of a data source. The
// API omits or masks most of them. Any other value would be stored in the state
// without a benefit.
func withoutSecrets(as attributes) attributes {
	var result attributes
	for _, a := range as {
		if isSecret(a.Field, secretInputs) || isSecret(a.Field, secretOutputs) {
			continue
		}
		a.fields = withoutSecrets(a.fields)
		if a.elem != nil {
			a.elem.fields = withoutSecrets(a.elem.fields)
		}
		result = append(result, a)
	}
	return result
}

// requestOptions are fields of requests that control the request and do not
// describe the object.
var requestOptions = []string{"validate_only", "dry_run"}

func convert(field apispec.Field, each func([]apispec.Field) attributes) *attribute {
	a := &attribute{Field: field}
	a.Fields, a.Elem = nil, nil
	if field.Kind == apispec.Object {
		a.fields = each(field.Fields)
	}
	if field.Elem != nil {
		a.elem = convert(*field.Elem, each)
	}
	return a
}

// outputs returns computed attributes for the fields of a response.
func outputs(fields []apispec.Field) attributes {
	var as attributes
	for _, field := range fields {
		if field.Deprecated {
			continue
		}
		a := convert(field, outputs)
		a.computed = true
		a.inResponse = true
		a.stable = isStable(field.Name)
		a.sensitive = isSecret(field, secretOutputs)
		a.secretOutput = a.sensitive
		as = append(as, a)
	}
	return as
}

// isStable reports whether a computed value is determined when an object is
// created. Values that are not stable are shown as unknown in the plan of an
// update.
func isStable(name string) bool {
	for _, prefix := range []string{"create_", "created_", "region_", "cloud_provider", "org_", "cluster_provider", "cluster_region", "cluster_type", "invite_time"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return name == "id" || strings.HasSuffix(name, "_id") ||
		slices.Contains([]string{"name", "creator", "user_prefix", "type", "access_key", "secret_key", "public_key", "private_key", "version", "email", "is_default_group"}, name)
}

// inputs returns configurable attributes for the fields of a request.
func inputs(fields []apispec.Field) attributes {
	var as attributes
	for _, field := range fields {
		if field.ReadOnly || field.Deprecated || slices.Contains(requestOptions, field.Name) {
			continue
		}
		a := convert(field, inputs)
		a.required = field.Required && field.Default == nil
		a.optional = !a.required
		a.sensitive = isSecret(field, secretInputs)
		as = append(as, a)
	}
	return as
}

// combine returns the attributes of a resource with the given fields of its
// create request and of its response.
func combine(request, response []apispec.Field) attributes {
	as := inputs(request)
	for _, field := range response {
		if field.Deprecated {
			continue
		}
		index := slices.IndexFunc(as, func(a *attribute) bool { return a.Name == field.Name })
		if index < 0 {
			as = append(as, outputs([]apispec.Field{field})...)
			continue
		}
		a := as[index]
		if a.sensitive || a.Kind != field.Kind {
			continue
		}
		requested := request[slices.IndexFunc(request, func(f apispec.Field) bool { return f.Name == field.Name })]
		a.inResponse = true
		a.DateTime = a.DateTime || field.DateTime
		if a.Description == "" {
			a.Description = field.Description
		}
		switch {
		case a.Kind == apispec.Object:
			a.fields = combine(requested.Fields, field.Fields)
		case a.Kind == apispec.List && a.elem.Kind == apispec.Object:
			a.elem.fields = combine(requested.Elem.Fields, field.Elem.Fields)
		}
		// The API returns a value for optional fields that are not configured.
		// An object with secrets is the exception: it is a choice of the user.
		a.computed = a.optional && !a.hasSecret()
	}
	return as
}

func (a *attribute) hasSecret() bool {
	found := a.sensitive && a.isInput()
	visit := func(_ string, nested *attribute) { found = found || (nested.sensitive && nested.isInput()) }
	a.fields.walk(visit)
	if a.elem != nil {
		a.elem.fields.walk(visit)
	}
	return found
}

// markForceNew marks the inputs that no operation changes in place. These are
// the inputs that are neither a field of the update request nor listed.
func (as attributes) markForceNew(update []apispec.Field, inPlace []string) {
	for _, a := range as {
		if !a.isInput() || a.local || a.immutable || slices.Contains(inPlace, a.Name) {
			continue
		}
		index := slices.IndexFunc(update, func(f apispec.Field) bool { return f.Name == a.Name })
		if index < 0 {
			a.forceNew = true
			continue
		}
		a.fields.markForceNew(update[index].Fields, nil)
		if a.elem != nil && update[index].Elem != nil {
			a.elem.fields.markForceNew(update[index].Elem.Fields, nil)
		}
	}
}

const (
	writeOnlySuffix        = "_wo"
	writeOnlyVersionSuffix = "_wo_version"
)

// withWriteOnly adds a write-only variant for each secret in a configuration.
// Terraform never stores the value of a write-only argument. As it cannot
// detect a change of the value either, there is an argument for its version.
func withWriteOnly(as attributes) attributes {
	var result attributes
	for _, a := range as {
		result = append(result, a)
		a.fields = withWriteOnly(a.fields)
		if a.elem != nil {
			a.elem.fields = withWriteOnly(a.elem.fields)
		}
		if !a.sensitive || !a.isInput() {
			continue
		}
		writeOnly := *a
		writeOnly.Name += writeOnlySuffix
		writeOnly.writeOnly = true
		writeOnly.required, writeOnly.optional, writeOnly.computed = false, true, false
		writeOnly.requires = []string{a.Name + writeOnlyVersionSuffix}
		writeOnly.Description = fmt.Sprintf("Write-only variant of `%s`, which is not stored in the state. Requires Terraform 1.11 or later. %s", a.Name, a.Description)
		version := &attribute{
			Field: apispec.Field{
				Name: a.Name + writeOnlyVersionSuffix, Kind: apispec.Int64,
				Description: fmt.Sprintf("The version of `%s`. Change it to apply a new value.", writeOnly.Name),
			},
			optional: true, local: true, forceNew: a.forceNew, immutable: a.immutable,
			requires: []string{writeOnly.Name},
		}
		if a.required {
			a.required, a.optional = false, true
			a.exactlyOneOf = []string{writeOnly.Name}
		} else {
			a.conflictsWith = append(a.conflictsWith, writeOnly.Name)
		}
		result = append(result, &writeOnly, version)
	}
	return result
}
