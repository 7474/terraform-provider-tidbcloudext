package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	actionschema "github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	ephemeralschema "github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// markdown returns the description for the documentation.
func (a *attribute) markdown() string {
	parts := []string{}
	if a.Description != "" {
		parts = append(parts, a.Description)
	}
	if a.isInput() && a.Default != nil {
		parts = append(parts, fmt.Sprintf("Defaults to `%v`.", a.Default))
	}
	if a.forceNew {
		parts = append(parts, "Changing this forces a new resource to be created.")
	}
	if a.immutable {
		parts = append(parts, "This cannot be changed after the creation.")
	}
	if a.secretOutput {
		parts = append(parts, "The API returns the full value only when the object is created.")
	}
	// Keep a list at the end of a description separate from what follows.
	separator := " "
	if strings.Contains(a.Description, "\n") {
		separator = "\n\n"
	}
	// The documentation shows attributes as items of a list. Indent further
	// lines, so that they belong to the item.
	return blankLine.ReplaceAllString(strings.ReplaceAll(strings.Join(parts, separator), "\n", "\n  "), "\n\n")
}

var blankLine = regexp.MustCompile(`\n +(?:\n|$)`)

func siblings(names []string) []path.Expression {
	expressions := make([]path.Expression, len(names))
	for i, name := range names {
		expressions[i] = path.MatchRelative().AtParent().AtName(name)
	}
	return expressions
}

func (a *attribute) stringValidators() []validator.String {
	if !a.isInput() {
		return nil
	}
	var v []validator.String
	if len(a.Enum) > 0 {
		v = append(v, stringvalidator.OneOf(a.Enum...))
	}
	if a.Pattern != "" {
		if re, err := regexp.Compile(a.Pattern); err == nil {
			v = append(v, stringvalidator.RegexMatches(re, "must match "+a.Pattern))
		}
	}
	if a.MinLen != nil && *a.MinLen > 0 {
		v = append(v, stringvalidator.UTF8LengthAtLeast(int(*a.MinLen)))
	}
	if a.MaxLen != nil {
		v = append(v, stringvalidator.UTF8LengthAtMost(int(*a.MaxLen)))
	}
	if a.Wire == apispec.WireNumber {
		v = append(v, stringvalidator.RegexMatches(numeric, "must be a number"))
	}
	if a.DateTime {
		v = append(v, dateTimeValidator{})
	}
	if a.duration {
		v = append(v, durationValidator{})
	}
	if len(a.exactlyOneOf) > 0 {
		v = append(v, stringvalidator.ExactlyOneOf(siblings(a.exactlyOneOf)...))
	}
	if len(a.conflictsWith) > 0 {
		v = append(v, stringvalidator.ConflictsWith(siblings(a.conflictsWith)...))
	}
	if len(a.requires) > 0 {
		v = append(v, stringvalidator.AlsoRequires(siblings(a.requires)...))
	}
	return v
}

var numeric = regexp.MustCompile(`^[0-9]+$`)

func (a *attribute) int64Validators() []validator.Int64 {
	if !a.isInput() {
		return nil
	}
	var v []validator.Int64
	if a.Min != nil {
		v = append(v, int64validator.AtLeast(*a.Min))
	}
	if a.Max != nil {
		v = append(v, int64validator.AtMost(*a.Max))
	}
	if len(a.conflictsWith) > 0 {
		v = append(v, int64validator.ConflictsWith(siblings(a.conflictsWith)...))
	}
	if len(a.requires) > 0 {
		v = append(v, int64validator.AlsoRequires(siblings(a.requires)...))
	}
	return v
}

func (a *attribute) float64Validators() []validator.Float64 {
	if !a.isInput() || a.Min == nil {
		return nil
	}
	return []validator.Float64{float64validator.AtLeast(float64(*a.Min))}
}

func (a *attribute) objectValidators() []validator.Object {
	var v []validator.Object
	if len(a.conflictsWith) > 0 {
		v = append(v, objectvalidator.ConflictsWith(siblings(a.conflictsWith)...))
	}
	return v
}

func elementType(a *attribute) attr.Type {
	switch a.Kind {
	case apispec.Bool:
		return types.BoolType
	case apispec.Int64:
		return types.Int64Type
	case apispec.Float64:
		return types.Float64Type
	default:
		return types.StringType
	}
}

func resourceAttributes(as attributes) map[string]resourceschema.Attribute {
	result := map[string]resourceschema.Attribute{}
	for _, a := range as {
		result[a.Name] = resourceAttribute(a)
	}
	return result
}

func resourceAttribute(a *attribute) resourceschema.Attribute {
	d := a.markdown()
	switch a.Kind {
	case apispec.Bool:
		return resourceschema.BoolAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive}
	case apispec.Int64:
		return resourceschema.Int64Attribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, Validators: a.int64Validators()}
	case apispec.Float64:
		return resourceschema.Float64Attribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, Validators: a.float64Validators()}
	case apispec.Map:
		return resourceschema.MapAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, ElementType: types.StringType}
	case apispec.Object:
		return resourceschema.SingleNestedAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, Validators: a.objectValidators(), Attributes: resourceAttributes(a.fields)}
	case apispec.List:
		if a.elem.Kind == apispec.Object {
			return resourceschema.ListNestedAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, NestedObject: resourceschema.NestedAttributeObject{Attributes: resourceAttributes(a.elem.fields)}}
		}
		return resourceschema.ListAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, ElementType: elementType(a.elem)}
	default:
		return resourceschema.StringAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, WriteOnly: a.writeOnly, Validators: a.stringValidators()}
	}
}

func dataSourceAttributes(as attributes) map[string]datasourceschema.Attribute {
	result := map[string]datasourceschema.Attribute{}
	for _, a := range as {
		result[a.Name] = dataSourceAttribute(a)
	}
	return result
}

func dataSourceAttribute(a *attribute) datasourceschema.Attribute {
	d := a.markdown()
	switch a.Kind {
	case apispec.Bool:
		return datasourceschema.BoolAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive}
	case apispec.Int64:
		return datasourceschema.Int64Attribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, Validators: a.int64Validators()}
	case apispec.Float64:
		return datasourceschema.Float64Attribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, Validators: a.float64Validators()}
	case apispec.Map:
		return datasourceschema.MapAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, ElementType: types.StringType}
	case apispec.Object:
		return datasourceschema.SingleNestedAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, Attributes: dataSourceAttributes(a.fields)}
	case apispec.List:
		if a.elem.Kind == apispec.Object {
			return datasourceschema.ListNestedAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, NestedObject: datasourceschema.NestedAttributeObject{Attributes: dataSourceAttributes(a.elem.fields)}}
		}
		return datasourceschema.ListAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, ElementType: elementType(a.elem)}
	default:
		return datasourceschema.StringAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive, Validators: a.stringValidators()}
	}
}

func actionAttributes(as attributes) map[string]actionschema.Attribute {
	result := map[string]actionschema.Attribute{}
	for _, a := range as {
		result[a.Name] = actionAttribute(a)
	}
	return result
}

func actionAttribute(a *attribute) actionschema.Attribute {
	d := a.markdown()
	switch a.Kind {
	case apispec.Bool:
		return actionschema.BoolAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional}
	case apispec.Int64:
		return actionschema.Int64Attribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Validators: a.int64Validators()}
	case apispec.Float64:
		return actionschema.Float64Attribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Validators: a.float64Validators()}
	case apispec.Map:
		return actionschema.MapAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, ElementType: types.StringType}
	case apispec.Object:
		return actionschema.SingleNestedAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Attributes: actionAttributes(a.fields)}
	case apispec.List:
		if a.elem.Kind == apispec.Object {
			return actionschema.ListNestedAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, NestedObject: actionschema.NestedAttributeObject{Attributes: actionAttributes(a.elem.fields)}}
		}
		return actionschema.ListAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, ElementType: elementType(a.elem)}
	default:
		if a.sensitive {
			// Terraform does not support write-only or sensitive arguments of actions.
			d += " The value is visible in plans. Use a variable that is marked as sensitive."
		}
		return actionschema.StringAttribute{MarkdownDescription: d, Required: a.required, Optional: a.optional, Validators: a.stringValidators()}
	}
}

// ephemeralAttributes supports the strings that the ephemeral resources have.
func ephemeralAttributes(as attributes) map[string]ephemeralschema.Attribute {
	result := map[string]ephemeralschema.Attribute{}
	for _, a := range as {
		result[a.Name] = ephemeralschema.StringAttribute{MarkdownDescription: a.markdown(), Required: a.required, Optional: a.optional, Computed: a.computed, Sensitive: a.sensitive}
	}
	return result
}

// dateTimeValidator requires an RFC 3339 timestamp.
type dateTimeValidator struct{}

func (dateTimeValidator) Description(context.Context) string {
	return "must be an RFC 3339 timestamp, such as 2026-01-02T15:04:05Z"
}

func (v dateTimeValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v dateTimeValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp", fmt.Sprintf("The value %s, got: %q.", v.Description(ctx), req.ConfigValue.ValueString()))
	}
}

// durationValidator requires a positive Go duration.
type durationValidator struct{}

func (durationValidator) Description(context.Context) string {
	return "must be a positive duration, such as 30s, 10m or 2h"
}

func (v durationValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v durationValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if d, err := time.ParseDuration(req.ConfigValue.ValueString()); err != nil || d <= 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid duration", fmt.Sprintf("The value %s, got: %q.", v.Description(ctx), req.ConfigValue.ValueString()))
	}
}
