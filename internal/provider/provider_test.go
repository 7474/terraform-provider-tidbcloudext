package provider

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// TestSchemas lets the framework check all schemas.
func TestSchemas(t *testing.T) {
	ctx := t.Context()
	p := &tidbcloudProvider{}
	var providerSchema provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &providerSchema)
	if diags := providerSchema.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Errorf("provider: %v", diags)
	}
	for _, d := range resourceDefinitions() {
		r := newResource(d)()
		var resp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("resource %s: %v", d.name, diags)
		}
		var identity resource.IdentitySchemaResponse
		r.(*genericResource).IdentitySchema(ctx, resource.IdentitySchemaRequest{}, &identity)
		if diags := identity.IdentitySchema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("identity of %s: %v", d.name, diags)
		}
		// The engine and the framework must agree on the types.
		if got, want := r.(*genericResource).attributes().tfType(), resp.Schema.Type().TerraformType(ctx); !want.Equal(got) {
			t.Errorf("resource %s: type = %s, want %s", d.name, got, want)
		}
	}
	for _, d := range dataSourceDefinitions() {
		s := newDataSource(d)()
		var resp datasource.SchemaResponse
		s.Schema(ctx, datasource.SchemaRequest{}, &resp)
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("data source %s: %v", d.name, diags)
		}
		if got, want := s.(*genericDataSource).attributes().tfType(), resp.Schema.Type().TerraformType(ctx); !want.Equal(got) {
			t.Errorf("data source %s: type = %s, want %s", d.name, got, want)
		}
	}
	for _, d := range actionDefinitions() {
		var resp action.SchemaResponse
		newAction(d)().Schema(ctx, action.SchemaRequest{}, &resp)
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("action %s: %v", d.name, diags)
		}
	}
	for _, d := range ephemeralDefinitions() {
		var resp ephemeral.SchemaResponse
		newEphemeralResource(d)().Schema(ctx, ephemeral.SchemaRequest{}, &resp)
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("ephemeral resource %s: %v", d.name, diags)
		}
	}
}

// TestOperationCoverage ensures that the provider uses every operation of the
// API. An update of the API documents makes it fail for new operations.
func TestOperationCoverage(t *testing.T) {
	used := map[string][]string{}
	use := func(service apispec.Service, by string, operations ...*operation) {
		for _, o := range operations {
			key := fmt.Sprintf("%s %s %s", service, o.method, o.path)
			used[key] = append(used[key], by)
			o.spec(service) // Panics for an operation that does not exist.
		}
	}
	for _, d := range resourceDefinitions() {
		use(d.service, "resource "+d.name, d.operations()...)
	}
	for _, d := range dataSourceDefinitions() {
		use(d.service, "data source "+d.name, d.read)
	}
	for _, d := range actionDefinitions() {
		use(d.service, "action "+d.name, d.operations()...)
	}
	for _, d := range ephemeralDefinitions() {
		use(d.service, "ephemeral resource "+d.name, d.open)
	}

	count := 0
	for _, source := range apispec.Sources() {
		for path, operations := range apispec.Get(source.Service).Paths {
			for method := range operations {
				count++
				key := fmt.Sprintf("%s %s %s", source.Service, strings.ToUpper(method), path)
				if used[key] == nil {
					t.Errorf("no resource, data source or action uses the operation %s", key)
				}
				// Every object that can be read has a data source.
				if method == "get" && !slices.ContainsFunc(used[key], func(by string) bool { return strings.HasPrefix(by, "data source ") }) {
					t.Errorf("no data source uses the operation %s", key)
				}
			}
		}
	}
	t.Logf("%d operations, %d resources, %d data sources, %d actions, %d ephemeral resources",
		count, len(resourceDefinitions()), len(dataSourceDefinitions()), len(actionDefinitions()), len(ephemeralDefinitions()))
}

// TestDescriptions ensures that every attribute is documented.
func TestDescriptions(t *testing.T) {
	check := func(owner string, as attributes) {
		names := map[string]bool{}
		as.walk(func(path string, a *attribute) {
			if names[path] {
				t.Errorf("%s: %s is defined twice", owner, path)
			}
			names[path] = true
			if regexp.MustCompile(`\]\(#`).MatchString(a.Description) {
				t.Errorf("%s: the description of %s has a relative link", owner, path)
			}
			if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(a.Name) {
				t.Errorf("%s: %s is not a valid name", owner, path)
			}
			if a.sensitive && a.isInput() == a.computed && a.computed {
				t.Errorf("%s: %s is a secret that is both configured and computed", owner, path)
			}
		})
	}
	for _, d := range resourceDefinitions() {
		check("resource "+d.name, d.attributes())
	}
	for _, d := range dataSourceDefinitions() {
		check("data source "+d.name, d.attributes())
	}
	for _, d := range actionDefinitions() {
		check("action "+d.name, d.attributes())
	}
}
