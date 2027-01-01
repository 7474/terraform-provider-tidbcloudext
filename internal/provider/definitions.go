package provider

import "strings"

func get(path string) *operation    { return &operation{method: "GET", path: path} }
func post(path string) *operation   { return &operation{method: "POST", path: path} }
func patch(path string) *operation  { return &operation{method: "PATCH", path: path} }
func remove(path string) *operation { return &operation{method: "DELETE", path: path} }

// at replaces the path of the URL.
func (o *operation) at(url string) *operation {
	o.url = url
	return o
}

// without returns an adjustment that removes attributes.
func without(names ...string) func(attributes) attributes {
	return func(as attributes) attributes { return as.without(names...) }
}

func (a *attribute) require() {
	a.required, a.optional, a.computed = true, false, false
}

// makeImmutable protects an object with data from a replacement because of an
// argument that is not worth the loss of the data.
func (a *attribute) makeImmutable() { a.immutable = true }

// lastSegment returns the ID at the end of a resource name.
func lastSegment(name any) string {
	text, _ := name.(string)
	return text[strings.LastIndex(text, "/")+1:]
}
