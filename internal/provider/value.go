package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// The values of attributes are handled as plain Go values:
//
//	null    nil
//	unknown unknown
//	string  string
//	bool    bool
//	number  int64 or float64
//	object  object
//	map     object with string values
//	list    []any
type object = map[string]any

type unknownValue struct{}

// unknown is the value of an attribute that is not known in a plan.
var unknown = unknownValue{}

func (as attributes) tfType() tftypes.Object {
	result := tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}
	for _, a := range as {
		result.AttributeTypes[a.Name] = a.tfType()
	}
	return result
}

func (a *attribute) tfType() tftypes.Type {
	switch a.Kind {
	case apispec.Bool:
		return tftypes.Bool
	case apispec.Int64, apispec.Float64:
		return tftypes.Number
	case apispec.Map:
		return tftypes.Map{ElementType: tftypes.String}
	case apispec.Object:
		return a.fields.tfType()
	case apispec.List:
		return tftypes.List{ElementType: a.elem.tfType()}
	default:
		return tftypes.String
	}
}

// fromTerraform converts the value of a configuration, plan or state. It
// returns nil for a resource that does not exist.
func (as attributes) fromTerraform(value tftypes.Value) (object, error) {
	if value.IsNull() || !value.IsKnown() {
		return nil, nil
	}
	var values map[string]tftypes.Value
	if err := value.As(&values); err != nil {
		return nil, err
	}
	result := object{}
	for _, a := range as {
		v, err := a.fromTerraform(values[a.Name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.Name, err)
		}
		result[a.Name] = v
	}
	return result, nil
}

func (a *attribute) fromTerraform(value tftypes.Value) (any, error) {
	if !value.IsKnown() {
		return unknown, nil
	}
	if value.IsNull() {
		return nil, nil
	}
	switch a.Kind {
	case apispec.Bool:
		var v bool
		err := value.As(&v)
		return v, err
	case apispec.Int64, apispec.Float64:
		var v big.Float
		if err := value.As(&v); err != nil {
			return nil, err
		}
		if a.Kind == apispec.Int64 {
			n, _ := v.Int64()
			return n, nil
		}
		n, _ := v.Float64()
		return n, nil
	case apispec.Object:
		return a.fields.fromTerraform(value)
	case apispec.Map:
		var values map[string]tftypes.Value
		if err := value.As(&values); err != nil {
			return nil, err
		}
		result := object{}
		for k, v := range values {
			converted, err := (&attribute{Field: apispec.Field{Kind: apispec.String}}).fromTerraform(v)
			if err != nil {
				return nil, err
			}
			result[k] = converted
		}
		return result, nil
	case apispec.List:
		var values []tftypes.Value
		if err := value.As(&values); err != nil {
			return nil, err
		}
		result := make([]any, len(values))
		for i, v := range values {
			converted, err := a.elem.fromTerraform(v)
			if err != nil {
				return nil, err
			}
			result[i] = converted
		}
		return result, nil
	default:
		var v string
		err := value.As(&v)
		return v, err
	}
}

// toTerraform converts an object back to a value for a plan or state.
func (as attributes) toTerraform(value object) tftypes.Value {
	values := map[string]tftypes.Value{}
	for _, a := range as {
		values[a.Name] = a.toTerraform(value[a.Name])
	}
	return tftypes.NewValue(as.tfType(), values)
}

func (a *attribute) toTerraform(value any) tftypes.Value {
	if value == nil {
		return tftypes.NewValue(a.tfType(), nil)
	}
	if value == any(unknown) {
		return tftypes.NewValue(a.tfType(), tftypes.UnknownValue)
	}
	switch v := value.(type) {
	case object:
		if a.Kind == apispec.Object {
			return a.fields.toTerraform(v)
		}
		values := map[string]tftypes.Value{}
		for k, element := range v {
			if element == any(unknown) {
				element = tftypes.UnknownValue
			}
			values[k] = tftypes.NewValue(tftypes.String, element)
		}
		return tftypes.NewValue(a.tfType(), values)
	case []any:
		values := make([]tftypes.Value, len(v))
		for i, element := range v {
			values[i] = a.elem.toTerraform(element)
		}
		return tftypes.NewValue(a.tfType(), values)
	default:
		return tftypes.NewValue(a.tfType(), v)
	}
}

// decode converts a JSON value of the API. Values of an unexpected type are
// treated as absent.
func (a *attribute) decode(value any) any {
	switch a.Kind {
	case apispec.Bool:
		if v, ok := value.(bool); ok {
			return v
		}
	case apispec.Int64:
		switch v := value.(type) {
		case json.Number:
			if n, err := v.Int64(); err == nil {
				return n
			}
		case string:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				return n
			}
		}
	case apispec.Float64:
		if v, ok := value.(json.Number); ok {
			if n, err := v.Float64(); err == nil {
				return n
			}
		}
	case apispec.Map:
		if v, ok := value.(object); ok {
			result := object{}
			for k, element := range v {
				result[k] = stringify(element)
			}
			return result
		}
	case apispec.Object:
		if v, ok := value.(object); ok {
			result := object{}
			for _, field := range a.fields {
				result[field.Name] = field.refresh(nil, v[field.JSON], true)
			}
			return result
		}
	case apispec.List:
		if v, ok := value.([]any); ok {
			result := make([]any, len(v))
			for i, element := range v {
				result[i] = a.elem.decode(element)
			}
			return result
		}
	default:
		if value != nil {
			return stringify(value)
		}
	}
	return nil
}

func stringify(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

// encode converts configured values to the JSON of a request with the given
// fields. Arguments that are not configured are left to the API.
func encode(fields []apispec.Field, config object) object {
	body := object{}
	for _, field := range fields {
		if field.ReadOnly {
			continue
		}
		value := config[field.Name]
		if value == nil {
			value = config[field.Name+writeOnlySuffix]
		}
		if value == nil && field.Required {
			value = defaultValue(field)
		}
		if value == nil || value == any(unknown) {
			continue
		}
		body[field.JSON] = encodeValue(field, value)
	}
	return body
}

func encodeValue(field apispec.Field, value any) any {
	switch v := value.(type) {
	case object:
		if field.Kind == apispec.Object {
			return encode(field.Fields, v)
		}
		return v
	case []any:
		result := make([]any, len(v))
		for i, element := range v {
			result[i] = encodeValue(*field.Elem, element)
		}
		return result
	case int64:
		if field.Wire == apispec.WireString {
			return strconv.FormatInt(v, 10)
		}
		return v
	case string:
		if field.Wire == apispec.WireNumber {
			return json.Number(v)
		}
		return v
	default:
		return v
	}
}

// defaultValue returns the documented default of the API.
func defaultValue(field apispec.Field) any {
	if n, ok := field.Default.(float64); ok && field.Kind == apispec.Int64 {
		return int64(n)
	}
	return field.Default
}

// apply returns the state after a create or update. The values of the plan are
// kept as they are, and unknown values are taken from the response.
func (as attributes) apply(plan, response object) object {
	result := object{}
	for _, a := range as {
		result[a.Name] = a.apply(plan[a.Name], response[a.JSON])
	}
	return result
}

func (a *attribute) apply(plan, response any) any {
	if a.writeOnly {
		return nil
	}
	if plan == any(unknown) {
		if a.local {
			return nil
		}
		return a.refresh(nil, response, true)
	}
	switch v := plan.(type) {
	case object:
		if a.Kind == apispec.Object {
			nested, _ := response.(object)
			return a.fields.apply(v, nested)
		}
	case []any:
		if a.elem.Kind != apispec.Object {
			return v
		}
		elements, _ := response.([]any)
		result := make([]any, len(v))
		for i := range v {
			var element any
			if len(elements) == len(v) {
				element = elements[i]
			}
			result[i] = a.elem.apply(v[i], element)
		}
		return result
	}
	return plan
}

// refresh returns the state for a response, given the prior state.
func (as attributes) refresh(prior, response object, importing bool) object {
	result := object{}
	for _, a := range as {
		result[a.Name] = a.refresh(prior[a.Name], response[a.JSON], importing)
	}
	return result
}

// refresh returns the value for the value in a response. With adopt, it takes
// values that are not in the prior state, which is the case for an import and
// for computed values.
func (a *attribute) refresh(prior, response any, adopt bool) any {
	switch {
	case a.writeOnly:
		return nil
	case a.local, !a.inResponse:
		return prior
	case a.secretOutput:
		if prior != nil || response == nil {
			return prior
		}
		if text := stringify(response); text != "" && !strings.Contains(text, "***") {
			return text
		}
		return nil
	case response == nil:
		if a.isInput() && !a.clearWhenAbsent {
			return prior
		}
		return nil
	case prior == nil && !a.computed && !adopt:
		return nil
	case prior == nil:
		return a.decode(response)
	}

	switch a.Kind {
	case apispec.Object:
		old, _ := prior.(object)
		current, ok := response.(object)
		if !ok {
			return prior
		}
		return a.fields.refresh(old, current, adopt)
	case apispec.Map:
		old, _ := prior.(object)
		result, _ := a.decode(response).(object)
		if a.isInput() {
			maps.DeleteFunc(result, func(k string, _ any) bool {
				_, known := old[k]
				return !known && isSystemLabel(k)
			})
		}
		return result
	case apispec.List:
		old, _ := prior.([]any)
		current, ok := response.([]any)
		if !ok {
			return prior
		}
		result := make([]any, len(current))
		for i, element := range current {
			var oldElement any
			if i < len(old) {
				oldElement = old[i]
			}
			if nested, ok := element.(object); ok && a.elem.Kind == apispec.Object {
				oldObject, _ := oldElement.(object)
				result[i] = a.elem.fields.refresh(oldObject, nested, true)
			} else {
				result[i] = a.elem.decode(element)
			}
		}
		// The API does not guarantee the order of all lists.
		if a.isInput() && sameElements(old, result) {
			return prior
		}
		return result
	default:
		result := a.decode(response)
		if a.DateTime && sameTime(prior, result) {
			return prior
		}
		return result
	}
}

// isSystemLabel reports whether the API sets a label or annotation by itself.
func isSystemLabel(key string) bool { return strings.HasPrefix(key, "tidb.cloud/") }

// sameElements compares lists without regard to their order.
func sameElements(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	rest := slices.Clone(b)
	for _, element := range a {
		i := slices.IndexFunc(rest, func(other any) bool { return reflect.DeepEqual(element, other) })
		if i < 0 {
			return false
		}
		rest = slices.Delete(rest, i, i+1)
	}
	return true
}

// sameTime compares timestamps in seconds, which is the precision of the API.
func sameTime(a, b any) bool {
	first, _ := a.(string)
	second, _ := b.(string)
	t, err := time.Parse(time.RFC3339, first)
	if err != nil {
		return false
	}
	u, err := time.Parse(time.RFC3339, second)
	return err == nil && t.Truncate(time.Second).Equal(u.Truncate(time.Second))
}

// differs reports whether a configuration asks for a change of the state.
// Arguments that are not configured do not.
func (a *attribute) differs(config, state any) bool {
	if config == nil || a.writeOnly {
		return false
	}
	if config == any(unknown) {
		return true
	}
	switch v := config.(type) {
	case object:
		old, _ := state.(object)
		if a.Kind == apispec.Object {
			if old == nil {
				return true
			}
			return slices.ContainsFunc(a.fields, func(f *attribute) bool { return f.differs(v[f.Name], old[f.Name]) })
		}
		for k, element := range v {
			if old[k] != element {
				return true
			}
		}
		for k := range old {
			if _, configured := v[k]; !configured && !isSystemLabel(k) {
				return true
			}
		}
		return false
	case []any:
		old, ok := state.([]any)
		if !ok || len(old) != len(v) {
			return true
		}
		for i := range v {
			if a.elem.differs(v[i], old[i]) {
				return true
			}
		}
		return false
	default:
		return config != state && (!a.DateTime || !sameTime(config, state))
	}
}

// planned is the outcome of planning an update.
type planned struct {
	value object
	// replace lists the top-level attributes that require a new resource.
	replace []string
	// immutable lists the top-level attributes that cannot be changed.
	immutable []string
}

// planUpdate determines the plan for an update. The framework marks all
// computed values that are not configured as unknown. Those that do not change
// get their value from the state, so that plans are easy to review.
func (as attributes) planUpdate(config, plan, state object) planned {
	result := planned{value: object{}}
	changed := false
	for _, a := range as {
		result.value[a.Name] = as.planValue(a, config, plan, state)
		c, s := config[a.Name], state[a.Name]
		changed = changed || a.planChanges(c, result.value[a.Name], s)
		if a.changes(c, s, func(a *attribute) bool { return a.forceNew }) {
			result.replace = append(result.replace, a.Name)
		}
		if a.changes(c, s, func(a *attribute) bool { return a.immutable }) {
			result.immutable = append(result.immutable, a.Name)
		}
	}
	if !changed {
		// Terraform assumes that a computed object was configured before if it
		// has required attributes, and plans its removal. The API returns such
		// objects by itself, so that there is nothing to do.
		result.value = state
	}
	return result
}

// planChanges reports whether a planned value differs from the state. Computed
// values that are unknown because of the plan itself do not count.
func (a *attribute) planChanges(config, plan, state any) bool {
	if config == any(unknown) {
		return true
	}
	if plan == any(unknown) {
		return false
	}
	switch v := plan.(type) {
	case object:
		if a.Kind != apispec.Object {
			break
		}
		old, ok := state.(object)
		if !ok {
			return true
		}
		c, _ := config.(object)
		return slices.ContainsFunc(a.fields, func(f *attribute) bool { return f.planChanges(c[f.Name], v[f.Name], old[f.Name]) })
	case []any:
		old, ok := state.([]any)
		if !ok || len(old) != len(v) {
			return true
		}
		c, _ := config.([]any)
		for i := range v {
			var element any
			if i < len(c) {
				element = c[i]
			}
			if a.elem.planChanges(element, v[i], old[i]) {
				return true
			}
		}
		return false
	}
	return !reflect.DeepEqual(plan, state)
}

// changes reports whether a configuration changes the attribute, or an
// attribute nested in it, for which the condition is true.
func (a *attribute) changes(config, state any, condition func(*attribute) bool) bool {
	if state == nil && !a.inResponse {
		// The API does not return the value, so that it is missing after an
		// import. It must not replace the imported resource.
		return false
	}
	removed := config == nil && state != nil && !a.computed && a.inResponse
	if !removed && !a.differs(config, state) {
		return false
	}
	if condition(a) {
		return true
	}
	switch v := config.(type) {
	case object:
		old, _ := state.(object)
		return slices.ContainsFunc(a.fields, func(f *attribute) bool { return f.changes(v[f.Name], old[f.Name], condition) })
	case []any:
		old, _ := state.([]any)
		for i := range min(len(v), len(old)) {
			if a.elem.changes(v[i], old[i], condition) {
				return true
			}
		}
	}
	return false
}

func (as attributes) planValue(a *attribute, config, plan, state object) any {
	c, p, s := config[a.Name], plan[a.Name], state[a.Name]
	if c == nil {
		if p != any(unknown) || s == nil {
			return p
		}
		if a.group != "" {
			for _, other := range as {
				if other.group == a.group && other.differs(config[other.Name], state[other.Name]) {
					return p
				}
			}
			return s
		}
		if a.isInput() || a.stable {
			return s
		}
		return p
	}
	switch v := c.(type) {
	case object:
		planObject, ok := p.(object)
		if a.Kind != apispec.Object || !ok {
			return p
		}
		old, _ := s.(object)
		return a.fields.planNested(v, planObject, old)
	case []any:
		planList, ok := p.([]any)
		old, _ := s.([]any)
		if !ok || a.elem.Kind != apispec.Object || len(old) != len(v) || len(planList) != len(v) {
			return p
		}
		result := make([]any, len(v))
		for i := range v {
			configElement, configOK := v[i].(object)
			planElement, planOK := planList[i].(object)
			oldElement, _ := old[i].(object)
			if !configOK || !planOK {
				result[i] = planList[i]
				continue
			}
			result[i] = a.elem.fields.planNested(configElement, planElement, oldElement)
		}
		return result
	}
	return p
}

func (as attributes) planNested(config, plan, state object) object {
	result := object{}
	for _, a := range as {
		result[a.Name] = as.planValue(a, config, plan, state)
	}
	return result
}
