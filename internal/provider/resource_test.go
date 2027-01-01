package provider

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testProviders returns the provider with short waiting times.
func testProviders() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"tidbcloudext": providerserver.NewProtocol6WithError(&tidbcloudProvider{
			version: "test", pollInterval: time.Millisecond, retryWaitMax: time.Millisecond,
		}),
	}
}

func findResource(t *testing.T, name string) *resourceDefinition {
	t.Helper()
	for _, d := range resourceDefinitions() {
		if d.name == name {
			return d
		}
	}
	t.Fatalf("resource %s does not exist", name)
	return nil
}

// importID joins the identifying attributes of a resource in the state.
func importID(d *resourceDefinition) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		r := s.RootModule().Resources["tidbcloudext_"+d.name+".test"]
		if r == nil {
			return "", fmt.Errorf("%s is not in the state", d.name)
		}
		parts := make([]string, len(d.ids))
		for i, name := range d.ids {
			parts[i] = r.Primary.Attributes[name]
		}
		return strings.Join(parts, "/"), nil
	}
}

// notImported returns the attributes that an import cannot determine.
func notImported(d *resourceDefinition) []string {
	var names []string
	d.attributes().walk(func(path string, a *attribute) {
		if a.isInput() && !a.inResponse && !slices.Contains(d.ids, path) && !slices.Contains(d.create.pathNames(d.rename), path) {
			names = append(names, path)
		}
		if a.secretOutput {
			names = append(names, path)
		}
	})
	return names
}

type lifecycleTest struct {
	config string
	// updated is the configuration of an update in place.
	updated string
	// values are the values that the server sets.
	values object
	// pending is the first state after the creation.
	pending string
	// setup registers further handlers.
	setup func(f *fakeAPI, o *fakeObjects)
	// ignore lists further attributes that an import cannot determine.
	ignore []string
	// created and changed check the requests.
	created func(t *testing.T, f *fakeAPI, d *resourceDefinition)
	changed func(t *testing.T, f *fakeAPI, d *resourceDefinition)
	// keeps indicates that the API cannot delete the object.
	keeps bool
}

func (test lifecycleTest) run(t *testing.T, name string, sparse bool) {
	d := findResource(t, name)
	f := newFakeAPI(t)
	objects := &fakeObjects{definition: d, sparse: sparse, values: test.values, pending: test.pending}
	objects.serve(f)
	if test.setup != nil {
		test.setup(f, objects)
	}

	address := "tidbcloudext_" + name + ".test"
	config := func(body string) string {
		return f.providerConfig() + fmt.Sprintf("resource \"tidbcloudext_%s\" \"test\" {\n%s\n}\n", name, body)
	}
	var idChecks []resource.TestCheckFunc
	for _, id := range d.ids {
		idChecks = append(idChecks, resource.TestCheckResourceAttrSet(address, id))
	}
	steps := []resource.TestStep{
		{
			Config: config(test.config),
			Check: resource.ComposeAggregateTestCheckFunc(append(idChecks, func(*terraform.State) error {
				if test.created != nil {
					test.created(t, f, d)
				}
				return nil
			})...),
		},
		{
			ResourceName: address, ImportState: true, ImportStateVerify: true,
			ImportStateIdFunc:                    importID(d),
			ImportStateVerifyIdentifierAttribute: d.ids[len(d.ids)-1],
			ImportStateVerifyIgnore:              append(notImported(d), test.ignore...),
		},
	}
	if test.updated != "" {
		steps = append(steps, resource.TestStep{
			Config: config(test.updated),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
			}},
			Check: func(*terraform.State) error {
				if test.changed != nil {
					test.changed(t, f, d)
				}
				return nil
			},
		})
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps:                    steps,
		CheckDestroy: func(*terraform.State) error {
			if remaining := len(objects.objects); !test.keeps && remaining > 0 {
				return fmt.Errorf("%d objects remain", remaining)
			}
			return nil
		},
	})
}

// TestResourceLifecycles creates, imports, updates and destroys each resource.
// The server either returns all documented fields or only those it was sent.
// Terraform fails if a plan is not empty after an apply, or if the result of
// an apply does not match the plan.
func TestResourceLifecycles(t *testing.T) {
	for _, d := range resourceDefinitions() {
		test, ok := lifecycleTests[d.name]
		if !ok {
			t.Errorf("resource %s has no test", d.name)
			continue
		}
		for mode, sparse := range map[string]bool{"full": false, "sparse": true} {
			t.Run(d.name+"/"+mode, func(t *testing.T) {
				t.Parallel()
				test.run(t, d.name, sparse)
			})
		}
	}
}

// expectBody compares the last request for an operation with JSON in Go syntax.
func expectBody(t *testing.T, requests []fakeRequest, want object) {
	t.Helper()
	if len(requests) == 0 {
		t.Error("the request was not sent")
		return
	}
	got, expected := fmt.Sprint(requests[len(requests)-1].body), fmt.Sprint(want)
	if got != expected {
		t.Errorf("request = %s\nwant %s", got, expected)
	}
}
