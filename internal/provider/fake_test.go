package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// fakeAPI is a server for all services. It checks the requests and its own
// responses against the API documents, so that tests without access to TiDB
// Cloud still detect requests that the API would not understand.
type fakeAPI struct {
	t      *testing.T
	server *httptest.Server

	mu       sync.Mutex
	handlers map[string]fakeHandler
	requests []fakeRequest
}

type fakeRequest struct {
	key    string
	params []string
	query  map[string][]string
	body   object
}

// fakeHandler returns the status and body of the response.
type fakeHandler func(fakeRequest) (int, any)

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, handlers: map[string]fakeHandler{}}
	f.server = httptest.NewServer(f)
	t.Cleanup(f.server.Close)
	return f
}

func operationKey(service apispec.Service, o *operation) string {
	return fmt.Sprintf("%s %s %s", service, o.method, o.path)
}

func (f *fakeAPI) handle(service apispec.Service, o *operation, handler fakeHandler) {
	o.spec(service)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[operationKey(service, o)] = handler
}

// count returns the number of requests for an operation.
func (f *fakeAPI) count(service apispec.Service, o *operation) int { return len(f.sent(service, o)) }

// sent returns the requests for an operation.
func (f *fakeAPI) sent(service apispec.Service, o *operation) []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []fakeRequest
	for _, r := range f.requests {
		if r.key == operationKey(service, o) {
			result = append(result, r)
		}
	}
	return result
}

func (f *fakeAPI) providerConfig() string {
	var b strings.Builder
	b.WriteString("provider \"tidbcloudext\" {\n  public_key  = \"public\"\n  private_key = \"private\"\n  endpoints = {\n")
	for _, source := range apispec.Sources() {
		fmt.Fprintf(&b, "    %s = \"%s/%s\"\n", source.Service, f.server.URL, source.Service)
	}
	b.WriteString("  }\n}\n")
	return b.String()
}

// pathPattern matches the URLs of a documented path. The parameters that stand
// for the name of an endpoint have several segments.
func pathPattern(path string) *regexp.Regexp {
	path = strings.Replace(path, "/dataApps/{endpoint.name}", "/{endpoint.name}", 1)
	var b strings.Builder
	rest := path
	for {
		start := strings.Index(rest, "{")
		if start < 0 {
			break
		}
		end := strings.Index(rest, "}")
		b.WriteString(regexp.QuoteMeta(rest[:start]))
		if rest[start:end+1] == "{endpoint.name}" {
			b.WriteString("(dataApps/[^/]+/endpoints/[^/]+)")
		} else {
			b.WriteString("([^/:]+)")
		}
		rest = rest[end+1:]
	}
	return regexp.MustCompile("^" + b.String() + regexp.QuoteMeta(rest) + "$")
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serviceName, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	service := apispec.Service(serviceName)
	path = "/" + path

	for documented, operations := range apispec.Get(service).Paths {
		spec := operations[strings.ToLower(r.Method)]
		match := pathPattern(documented).FindStringSubmatch(path)
		if spec == nil || match == nil {
			continue
		}
		request := fakeRequest{key: fmt.Sprintf("%s %s %s", service, r.Method, documented), params: match[1:], query: r.URL.Query()}
		f.checkRequest(spec, &request, r)

		f.mu.Lock()
		defer f.mu.Unlock()
		recorded := request
		recorded.body = clone(request.body) // Handlers change the body.
		f.requests = append(f.requests, recorded)
		handler := f.handlers[request.key]
		if handler == nil {
			f.t.Errorf("unexpected request %s", request.key)
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		status, response := handler(request)
		if response == nil {
			w.WriteHeader(status)
			return
		}
		raw, err := json.Marshal(response)
		if err != nil {
			f.t.Errorf("%s: %s", request.key, err)
		}
		if status == http.StatusOK && !strings.Contains(request.key, "/apiKeys") { // See dataAppAPIKeyFields.
			f.checkResponse(spec, request.key, raw)
		}
		w.WriteHeader(status)
		_, _ = w.Write(raw)
		return
	}
	f.t.Errorf("the API has no operation %s %s %s", service, r.Method, path)
	w.WriteHeader(http.StatusNotFound)
}

func (f *fakeAPI) checkRequest(spec *apispec.Operation, request *fakeRequest, r *http.Request) {
	parameters := spec.Params("query")
	for name, values := range request.query {
		index := slices.IndexFunc(parameters, func(p apispec.Field) bool { return p.JSON == name })
		if index < 0 {
			f.t.Errorf("%s: unknown query parameter %s", request.key, name)
			continue
		}
		p := parameters[index]
		if p.Kind == apispec.List {
			p = *p.Elem
		} else if len(values) > 1 {
			f.t.Errorf("%s: %d values for the query parameter %s", request.key, len(values), name)
		}
		for _, value := range values {
			if len(p.Enum) > 0 && !slices.Contains(p.Enum, value) {
				f.t.Errorf("%s: %s=%s is not one of %v", request.key, name, value, p.Enum)
			}
		}
	}
	for _, p := range parameters {
		if p.Required && len(request.query[p.JSON]) == 0 {
			f.t.Errorf("%s: the query parameter %s is missing", request.key, p.JSON)
		}
	}

	raw, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Errorf("%s: %s", request.key, err)
	}
	if len(raw) > 0 != spec.HasBody() {
		f.t.Errorf("%s: the request has the body %q", request.key, raw)
	}
	if len(raw) == 0 {
		return
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&request.body); err != nil {
		f.t.Errorf("%s: %s", request.key, err)
	}
	checkObject(f.t, request.key+" request", spec.Body(), request.body, true)
}

func (f *fakeAPI) checkResponse(spec *apispec.Operation, key string, raw []byte) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		f.t.Errorf("%s: %s", key, err)
	}
	fields := spec.Result()
	if list, ok := value.([]any); ok {
		for _, element := range list {
			checkObject(f.t, key+" response", fields, element, false)
		}
		return
	}
	checkObject(f.t, key+" response", fields, value, false)
}

// checkObject reports differences between a JSON object and the documented
// fields.
func checkObject(t *testing.T, path string, fields []apispec.Field, value any, isRequest bool) {
	t.Helper()
	o, ok := value.(object)
	if !ok {
		t.Errorf("%s: %v is not an object", path, value)
		return
	}
	for name, v := range o {
		index := slices.IndexFunc(fields, func(f apispec.Field) bool { return f.JSON == name })
		if index < 0 {
			t.Errorf("%s: unknown field %s", path, name)
			continue
		}
		if isRequest && fields[index].ReadOnly {
			t.Errorf("%s: the field %s is read-only", path, name)
		}
		checkValue(t, path+"."+name, fields[index], v, isRequest)
	}
	for _, f := range fields {
		if _, ok := o[f.JSON]; isRequest && f.Required && !f.ReadOnly && !ok {
			t.Errorf("%s: the field %s is missing", path, f.JSON)
		}
	}
}

func checkValue(t *testing.T, path string, field apispec.Field, value any, isRequest bool) {
	t.Helper()
	valid := false
	switch v := value.(type) {
	case nil:
		valid = !isRequest
	case string:
		valid = (field.Kind == apispec.String && field.Wire == apispec.WireNative) || field.Wire == apispec.WireString
		if len(field.Enum) > 0 && v != "" && !slices.Contains(field.Enum, v) {
			t.Errorf("%s: %q is not one of %v", path, v, field.Enum)
		}
	case bool:
		valid = field.Kind == apispec.Bool
	case json.Number:
		valid = (field.Kind == apispec.Int64 && field.Wire == apispec.WireNative) || field.Kind == apispec.Float64 || field.Wire == apispec.WireNumber
	case []any:
		valid = field.Kind == apispec.List
		if valid {
			for i, element := range v {
				checkValue(t, path+"["+strconv.Itoa(i)+"]", *field.Elem, element, isRequest)
			}
		}
	case object:
		valid = field.Kind == apispec.Map || field.Kind == apispec.Object
		if field.Kind == apispec.Object {
			checkObject(t, path, field.Fields, v, isRequest)
		}
	}
	if !valid {
		t.Errorf("%s: %#v has the wrong type", path, value)
	}
}

// sampleSecret is the value of all secrets in a sample.
const sampleSecret = "****************1234"

// sample returns a response with a value for every documented field.
func sample(fields []apispec.Field) object {
	result := object{}
	for _, f := range fields {
		result[f.JSON] = sampleValue(f)
	}
	return result
}

func sampleValue(f apispec.Field) any {
	switch {
	case slices.Contains(secretInputs, f.Name) || slices.Contains(secretOutputs, f.Name):
		return sampleSecret
	case f.Kind == apispec.List:
		return []any{sampleValue(*f.Elem)}
	case f.Kind == apispec.Object:
		return sample(f.Fields)
	case f.Kind == apispec.Map:
		return object{"tidb.cloud/organization": "1"}
	case f.Kind == apispec.Bool:
		return true
	case f.Wire == apispec.WireNumber, f.Kind == apispec.Float64:
		return json.Number("7")
	case f.Wire == apispec.WireString:
		return "7"
	case f.Kind == apispec.Int64:
		return json.Number("7")
	case len(f.Enum) > 0:
		return f.Enum[0]
	case f.DateTime:
		return "2026-01-02T03:04:05Z"
	default:
		return "sample-" + f.Name
	}
}

// fakeObjects emulates the objects of a resource with the documented
// operations.
type fakeObjects struct {
	definition *resourceDefinition
	// sparse omits the fields that were not in a request.
	sparse bool
	// values are set by the server on creation.
	values object
	// pending is the state before the object is ready.
	pending string
	// onUpdate applies an update request instead of merging it.
	onUpdate func(stored, body object)

	nextID  int
	objects map[string]object
	polls   map[string]int
}

// serve registers the handlers for the operations of the definition.
func (o *fakeObjects) serve(f *fakeAPI) {
	d := o.definition
	o.objects, o.polls = map[string]object{}, map[string]int{}
	idField := d.idField
	if idField == "" {
		idField = d.attributes().get(d.ids[len(d.ids)-1]).JSON
	}

	f.handle(d.service, d.create, func(r fakeRequest) (int, any) {
		body := r.body
		if d.createField != "" {
			body, _ = body[d.createField].(object)
		}
		stored := object{}
		if !o.sparse {
			stored = sample(d.readFields())
		}
		if parents := d.create.pathNames(d.rename); len(r.params) > 0 && slices.Contains(parents, d.ids[len(d.ids)-1]) {
			if existing := o.objects[r.params[len(r.params)-1]]; existing != nil {
				stored = existing // The object is a part of its parent.
			}
		}
		hideSecrets(body)
		merge(stored, body)
		merge(stored, o.values)
		// The ID is a parameter of the path for objects that always exist.
		id := ""
		if parents := d.create.pathNames(d.rename); slices.Contains(parents, d.ids[len(d.ids)-1]) {
			id = r.params[len(r.params)-1]
		} else if given, ok := body[idField].(string); ok {
			id = given
		} else {
			o.nextID++
			id = strconv.Itoa(1000 + o.nextID)
			if idField == "endpoint_id" {
				stored["name"] = "dataApps/" + r.params[0] + "/endpoints/" + id
			} else {
				stored[idField] = id
			}
		}
		o.objects[id] = stored
		if d.createResult != "" {
			return http.StatusOK, object{d.createResult: only(stored, d.readFields())}
		}
		fields := d.create.spec(d.service).Result()
		if d.responseFields != nil {
			fields = d.readFields()
		}
		return http.StatusOK, only(stored, fields)
	})

	current := func(id string) object {
		stored := only(o.objects[id], d.readFields())
		o.polls[id]++
		if d.check != nil && o.pending != "" && o.polls[id] == 1 {
			path := strings.Split(d.check.path, ".")
			target := stored
			for _, name := range path[:len(path)-1] {
				nested, _ := target[name].(object)
				nested = maps.Clone(nested)
				target[name] = nested
				target = nested
			}
			target[path[len(path)-1]] = o.pending
		}
		return stored
	}
	if d.readList != "" {
		f.handle(d.service, d.read, func(fakeRequest) (int, any) {
			elements := []any{}
			for _, id := range slices.Sorted(maps.Keys(o.objects)) {
				elements = append(elements, current(id))
			}
			return http.StatusOK, object{d.readList: elements}
		})
	} else {
		f.handle(d.service, d.read, func(r fakeRequest) (int, any) {
			id := lastSegment(r.params[len(r.params)-1])
			if o.objects[id] == nil {
				return http.StatusNotFound, object{"code": 5, "message": "not found"}
			}
			if d.readResult != "" {
				return http.StatusOK, object{d.readResult: current(id)}
			}
			return http.StatusOK, current(id)
		})
	}
	if d.update != nil && d.update != d.create && operationKey(d.service, d.update) != operationKey(d.service, d.create) {
		f.handle(d.service, d.update, func(r fakeRequest) (int, any) {
			stored := o.objects[lastSegment(r.params[len(r.params)-1])]
			hideSecrets(r.body)
			if o.onUpdate != nil {
				o.onUpdate(stored, r.body)
			} else {
				merge(stored, r.body)
			}
			return http.StatusOK, only(stored, d.update.spec(d.service).Result())
		})
	}
	if d.delete != nil {
		f.handle(d.service, d.delete, func(r fakeRequest) (int, any) {
			id := lastSegment(r.params[len(r.params)-1])
			if o.objects[id] == nil {
				return http.StatusNotFound, nil
			}
			delete(o.objects, id)
			return http.StatusOK, object{}
		})
	}
}

// only removes the fields that are not documented for a response.
func only(response object, fields []apispec.Field) object {
	result := object{}
	for _, f := range fields {
		v, ok := response[f.JSON]
		if !ok {
			continue
		}
		if nested, ok := v.(object); ok && f.Kind == apispec.Object {
			v = only(nested, f.Fields)
		}
		result[f.JSON] = v
	}
	return result
}

func clone(value object) object {
	if value == nil {
		return nil
	}
	result := object{}
	for k, v := range value {
		if nested, ok := v.(object); ok {
			v = clone(nested)
		}
		result[k] = v
	}
	return result
}

// merge copies values like the API does: objects are merged and lists are
// replaced.
func merge(target, source object) {
	for k, v := range source {
		nested, isObject := v.(object)
		old, wasObject := target[k].(object)
		if isObject && wasObject {
			merge(old, nested)
		} else {
			target[k] = v
		}
	}
}

// hideSecrets masks the secrets of a request like the API does.
func hideSecrets(body object) {
	for k, v := range body {
		if nested, ok := v.(object); ok {
			hideSecrets(nested)
		} else if _, isText := v.(string); isText && slices.Contains(secretInputs, apispec.SnakeCase(k)) {
			body[k] = "****"
		}
	}
}
