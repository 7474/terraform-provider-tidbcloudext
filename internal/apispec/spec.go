// Package apispec exposes the published OpenAPI documents of the TiDB Cloud API
// as a small, typed model.
//
// The documents under specs/ are normalized copies of the files that the
// official API reference renders (see update/main.go for their origin). They
// are the single source for the attribute names, types, descriptions and
// constraints of the provider, so that its schemas closely match the API.
package apispec

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

//go:embed specs/*.json
var specFS embed.FS

// Service identifies one of the hosts that the TiDB Cloud API is split into.
type Service string

// The services of the TiDB Cloud API.
const (
	// V1Beta is the original API: projects and v1beta clusters, backups and restores.
	V1Beta Service = "v1beta"
	// IAM manages API keys, members and audit logs.
	IAM Service = "iam"
	// Dedicated manages TiDB Cloud Dedicated.
	Dedicated Service = "dedicated"
	// Serverless manages TiDB Cloud Starter and TiDB Cloud Essential.
	Serverless Service = "serverless"
	// Billing returns bills and usage.
	Billing Service = "billing"
	// DataService manages Data Apps.
	DataService Service = "dataservice"
	// MSP is the deprecated API for managed service providers.
	MSP Service = "msp"
	// Premium is the v1beta2 API for TiDB Cloud Premium and newer Essential instances.
	Premium Service = "premium"
)

// Source describes where the document of a service comes from.
type Source struct {
	Service Service
	// URL is the document that the API reference renders.
	URL string
	// Reference is the page of the API reference.
	Reference string
}

// Sources lists the documents of all services.
func Sources() []Source {
	const download = "https://docs-download.pingcap.com/api/"
	const reference = "https://docs.pingcap.com/tidbcloud/api/"
	return []Source{
		{V1Beta, download + "tidbcloud-oas.json", reference + "v1beta/"},
		{IAM, download + "tidbcloud-oas-v1beta1-iam.swagger.json", reference + "v1beta1/iam/"},
		{Dedicated, download + "tidbcloud-oas-v1beta1-dedicated.swagger.json", reference + "v1beta1/dedicated/"},
		{Serverless, download + "tidbcloud-oas-v1beta1-serverless.swagger.json", reference + "v1beta1/serverless/"},
		{Billing, download + "tidbcloud-oas-v1beta1-billing.swagger.json", reference + "v1beta1/billing/"},
		{DataService, download + "tidbcloud-oas-v1beta1-dataservice.swagger.json", reference + "v1beta1/dataservice/"},
		{MSP, download + "tidbcloud-oas-v1beta1-msp.json", reference + "v1beta1/msp/"},
		{Premium, download + "tidbcloud-oas-v1beta2-premium.swagger.json", reference + "v1beta2/"},
	}
}

// Document is the part of an OpenAPI 2.0 document that the provider uses.
type Document struct {
	Host        string                           `json:"host"`
	BasePath    string                           `json:"basePath,omitempty"`
	Paths       map[string]map[string]*Operation `json:"paths"`
	Definitions map[string]*Schema               `json:"definitions,omitempty"`

	reference string
}

// Operation is an API operation.
type Operation struct {
	Summary     string       `json:"summary,omitempty"`
	Description string       `json:"description,omitempty"`
	Parameters  []*Parameter `json:"parameters,omitempty"`
	// Response is the schema of the successful response, if it has a body.
	Response *Schema `json:"response,omitempty"`

	doc *Document
}

// Parameter is a path, query or body parameter.
type Parameter struct {
	In       string  `json:"in"`
	Name     string  `json:"name"`
	Required bool    `json:"required,omitempty"`
	Schema   *Schema `json:"schema"`
}

// Schema is a JSON schema.
type Schema struct {
	Ref                  string             `json:"$ref,omitempty"`
	AllOf                []*Schema          `json:"allOf,omitempty"`
	Type                 string             `json:"type,omitempty"`
	Format               string             `json:"format,omitempty"`
	Description          string             `json:"description,omitempty"`
	Enum                 []string           `json:"enum,omitempty"`
	Default              json.RawMessage    `json:"default,omitempty"`
	ReadOnly             bool               `json:"readOnly,omitempty"`
	Required             []string           `json:"required,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	AdditionalProperties *Schema            `json:"additionalProperties,omitempty"`
	Pattern              string             `json:"pattern,omitempty"`
	MinLength            *int64             `json:"minLength,omitempty"`
	MaxLength            *int64             `json:"maxLength,omitempty"`
	Minimum              *int64             `json:"minimum,omitempty"`
	Maximum              *int64             `json:"maximum,omitempty"`
}

var load = sync.OnceValue(func() map[Service]*Document {
	docs := map[Service]*Document{}
	for _, source := range Sources() {
		raw, err := specFS.ReadFile("specs/" + string(source.Service) + ".json")
		if err != nil {
			panic(err)
		}
		doc := &Document{}
		if err := json.Unmarshal(raw, doc); err != nil {
			panic(fmt.Sprintf("parsing the %s API document: %s", source.Service, err))
		}
		doc.reference = source.Reference
		for _, operations := range doc.Paths {
			for _, operation := range operations {
				operation.doc = doc
			}
		}
		docs[source.Service] = doc
	}
	return docs
})

// Get returns the document of a service.
func Get(service Service) *Document {
	return load()[service]
}

// Operation returns the operation for a method and a path as they are written
// in the document. The set of operations is fixed at build time, so that an
// unknown operation is a programming error.
func (d *Document) Operation(method, path string) *Operation {
	operation := d.Paths[path][strings.ToLower(method)]
	if operation == nil {
		panic(fmt.Sprintf("operation %s %s is not in the API document of %s", method, path, d.Host))
	}
	return operation
}

// Resolve follows references and merges allOf compositions.
func (d *Document) Resolve(schema *Schema) *Schema {
	if schema == nil {
		return nil
	}
	ref := schema.Ref
	if strings.HasPrefix(schema.Type, "#/definitions/") {
		// The Data Service document has references written as types.
		ref = schema.Type
	}
	var target *Schema
	switch {
	case ref != "":
		target = d.Definitions[strings.TrimPrefix(ref, "#/definitions/")]
		if target == nil {
			panic(fmt.Sprintf("definition %s is not in the API document of %s", ref, d.Host))
		}
	case len(schema.AllOf) == 1:
		target = schema.AllOf[0]
	default:
		return schema
	}
	resolved := *d.Resolve(target)
	if schema.Description != "" {
		resolved.Description = schema.Description
	}
	if schema.Default != nil {
		resolved.Default = schema.Default
	}
	resolved.ReadOnly = resolved.ReadOnly || schema.ReadOnly
	return &resolved
}

// Kind is the type of a field.
type Kind int

// The kinds of fields.
const (
	String Kind = iota + 1
	Bool
	Int64
	Float64
	Object
	List
	// Map is a map of strings.
	Map
)

// Wire is the JSON representation of a field when it is not the one that is
// implied by its kind.
type Wire int

// The JSON representations.
const (
	// WireNative is the representation implied by the kind.
	WireNative Wire = iota
	// WireString is a 64-bit integer that is a string in JSON.
	WireString
	// WireNumber is an identifier that is a number in JSON.
	WireNumber
)

// Field is a field of a request or response message.
type Field struct {
	// Name is the name in snake case, as it is used in Terraform.
	Name string
	// JSON is the name in the API.
	JSON        string
	Kind        Kind
	Wire        Wire
	Description string
	Required    bool
	ReadOnly    bool
	Deprecated  bool
	// DateTime indicates an RFC 3339 timestamp.
	DateTime bool
	// Default is the documented default of the API, or nil.
	Default any
	Enum    []string
	Pattern string
	MinLen  *int64
	MaxLen  *int64
	Min     *int64
	Max     *int64
	// Elem is the element of a list. Its name is empty.
	Elem *Field
	// Fields are the fields of an object.
	Fields []Field
}

// maxRecursion is the number of times that a message may contain itself.
// Terraform has no recursive types. The only recursive message is the cost of
// a service, which has the levels product, component and category.
const maxRecursion = 3

// Body returns the fields of the request body.
func (o *Operation) Body() []Field {
	for _, p := range o.Parameters {
		if p.In == "body" {
			return o.doc.fields(p.Schema, nil)
		}
	}
	return nil
}

// HasBody indicates whether the operation takes a request body.
func (o *Operation) HasBody() bool {
	return slices.ContainsFunc(o.Parameters, func(p *Parameter) bool { return p.In == "body" })
}

// Result returns the fields of the response. For a response that is a list,
// it returns the fields of an element.
func (o *Operation) Result() []Field {
	if o.Response == nil {
		return nil
	}
	schema := o.doc.Resolve(o.Response)
	if schema.Type == "array" {
		schema = o.doc.Resolve(schema.Items)
	}
	return o.doc.fields(schema, nil)
}

// Params returns the path or query parameters.
func (o *Operation) Params(in string) []Field {
	var fields []Field
	for _, p := range o.Parameters {
		if p.In != in {
			continue
		}
		field := o.doc.field(p.Name[strings.LastIndex(p.Name, ".")+1:], p.Schema, nil)
		field.JSON = p.Name
		field.Required = p.Required
		fields = append(fields, field)
	}
	return fields
}

func (d *Document) fields(schema *Schema, seen []*Schema) []Field {
	// Count the definition itself and not the copy that Resolve returns.
	definition := schema
	for definition.Ref != "" || len(definition.AllOf) == 1 {
		if definition.Ref != "" {
			definition = d.Definitions[strings.TrimPrefix(definition.Ref, "#/definitions/")]
		} else {
			definition = definition.AllOf[0]
		}
	}
	depth := 0
	for _, s := range seen {
		if s == definition {
			depth++
		}
	}
	if depth >= maxRecursion {
		return nil
	}
	seen = append(slices.Clone(seen), definition)

	resolved := d.Resolve(schema)
	fields := make([]Field, 0, len(resolved.Properties))
	for name, property := range resolved.Properties {
		field := d.field(name, property, seen)
		if field.Kind == List && field.Elem.Kind == Object && field.Elem.Fields == nil {
			continue // The recursion ends here.
		}
		field.Required = slices.Contains(resolved.Required, name)
		fields = append(fields, field)
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
	return fields
}

func (d *Document) field(name string, schema *Schema, seen []*Schema) Field {
	s := d.Resolve(schema)
	field := Field{
		Name:        SnakeCase(name),
		JSON:        name,
		Description: d.cleanDescription(s.Description),
		ReadOnly:    s.ReadOnly || strings.HasPrefix(s.Description, "[Output Only]"),
		Deprecated:  strings.HasPrefix(s.Description, "**Deprecated.**") || strings.HasPrefix(s.Description, "Deprecated."),
		Pattern:     s.Pattern,
		MinLen:      s.MinLength,
		MaxLen:      s.MaxLength,
		Min:         s.Minimum,
		Max:         s.Maximum,
	}
	if field.MinLen != nil && field.MaxLen != nil && *field.MinLen > *field.MaxLen {
		// The limits of the description of a Data App are swapped in the document.
		field.MinLen, field.MaxLen = field.MaxLen, field.MinLen
	}
	for _, value := range s.Enum {
		if !strings.HasSuffix(value, "UNSPECIFIED") {
			field.Enum = append(field.Enum, value)
		}
	}
	if s.Default != nil {
		_ = json.Unmarshal(s.Default, &field.Default)
		if text, ok := field.Default.(string); ok && strings.HasSuffix(text, "UNSPECIFIED") {
			field.Default = nil // The API rejects the value.
		}
	}

	isID := strings.HasSuffix(field.Name, "_id") || field.Name == "id"
	switch s.Type {
	case "string", "DATADOG": // DATADOG is a mistake in the Dedicated document.
		field.Kind = String
		field.DateTime = s.Format == "date-time"
		if (s.Format == "int64" || s.Format == "uint64") && !isID && !strings.HasSuffix(field.Name, "_tso") {
			field.Kind = Int64
			field.Wire = WireString
		}
	case "boolean":
		field.Kind = Bool
	case "integer":
		field.Kind = Int64
		if isID {
			field.Kind = String
			field.Wire = WireNumber
		}
	case "number":
		field.Kind = Float64
	case "array":
		field.Kind = List
		elem := d.field("", s.Items, seen)
		field.Elem = &elem
	case "object", "":
		if s.AdditionalProperties != nil && len(s.Properties) == 0 && d.Resolve(s.AdditionalProperties).Type == "string" {
			field.Kind = Map
			break
		}
		field.Kind = Object
		field.Fields = d.fields(schema, seen)
	default:
		panic(fmt.Sprintf("unsupported type %q of %s", s.Type, name))
	}
	return field
}

var (
	anchorLink   = regexp.MustCompile(`\]\((#[^)]*)\)`)
	fieldPath    = regexp.MustCompile("`[a-z]+[A-Z][A-Za-z0-9]*(\\.[a-z][A-Za-z0-9]*)*`|`[a-z][A-Za-z0-9]*\\.[a-z]+[A-Z][A-Za-z0-9]*`")
	listItem     = regexp.MustCompile(`\n\n+( *- )`)
	wordBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	acronym      = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
)

// cleanDescription makes links into the API reference absolute, and uses the
// names of Terraform for the fields that the description refers to.
func (d *Document) cleanDescription(description string) string {
	description = strings.TrimSpace(strings.TrimPrefix(description, "[Output Only]"))
	description = anchorLink.ReplaceAllString(description, "]("+d.reference+"$1)")
	description = fieldPath.ReplaceAllStringFunc(description, func(path string) string {
		segments := strings.Split(strings.Trim(path, "`"), ".")
		for i, segment := range segments {
			segments[i] = SnakeCase(segment)
		}
		return "`" + strings.Join(segments, ".") + "`"
	})
	// Keep the items of a list together, but separate it from the text before.
	return strings.ReplaceAll(listItem.ReplaceAllString(description, "\n$1"), ":\n- ", ":\n\n- ")
}

// SnakeCase converts a name of the API to the name that is used in Terraform.
func SnakeCase(name string) string {
	name = acronym.ReplaceAllString(name, "${1}_${2}")
	name = wordBoundary.ReplaceAllString(name, "${1}_${2}")
	return strings.ToLower(strings.NewReplacer("-", "_", ".", "_").Replace(name))
}
