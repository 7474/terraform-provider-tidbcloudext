package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// argument returns a value for a required argument.
func argument(a *attribute) string {
	switch {
	case len(a.Enum) > 0:
		return fmt.Sprintf("%q", a.Enum[0])
	case a.Name == "billed_month":
		return `"2026-01"`
	default:
		return fmt.Sprintf("%q", "test-"+a.Name)
	}
}

// serveSample returns a value for all documented fields.
func serveSample(f *fakeAPI, d *dataSourceDefinition) {
	spec := d.read.spec(d.service)
	f.handle(d.service, d.read, func(r fakeRequest) (int, any) {
		if d.list != "" {
			fields := spec.Result()
			if d.listKey == "" {
				return http.StatusOK, []any{sample(fields), sample(fields)}
			}
			element := sample(fieldNamed(fields, d.listKey))
			// Return two pages where the API has pages.
			response := object{d.listKey: []any{element}}
			for _, p := range spec.Params("query") {
				switch p.Name {
				case "page_token":
					if r.query["pageToken"] == nil {
						response["nextPageToken"] = "next"
					}
				case "page":
					response["total"] = json.Number("2")
				}
			}
			if response["nextPageToken"] == nil && response["total"] == nil && r.query["pageToken"] == nil {
				response[d.listKey] = []any{element, element}
			}
			return http.StatusOK, response
		}
		if d.responseFields != nil {
			return http.StatusOK, sample(d.responseFields())
		}
		return http.StatusOK, sample(spec.Result())
	})
}

// TestDataSources reads every data source from a server that returns a value
// for all documented fields, and expects that none of them is lost.
func TestDataSources(t *testing.T) {
	t.Parallel()
	f := newFakeAPI(t)
	var config strings.Builder
	config.WriteString(f.providerConfig())
	var checks []resource.TestCheckFunc

	for _, d := range dataSourceDefinitions() {
		serveSample(f, d)

		as := d.attributes()
		fmt.Fprintf(&config, "data \"tidbcloudext_%s\" \"test\" {\n", d.name)
		for _, a := range as {
			if a.required {
				fmt.Fprintf(&config, "  %s = %s\n", a.Name, argument(a))
			}
		}
		config.WriteString("}\n")

		address := "data.tidbcloudext_" + d.name + ".test"
		if d.list != "" {
			checks = append(checks, resource.TestCheckResourceAttr(address, d.list+".#", "2"))
			as = as.get(d.list).elem.fields
			for _, a := range as {
				if a.Kind == apispec.String && !a.secretOutput {
					checks = append(checks, resource.TestCheckResourceAttrSet(address, d.list+".0."+a.Name))
				}
			}
			continue
		}
		as.walk(func(path string, a *attribute) {
			if a.computed && a.Kind != apispec.Object && a.Kind != apispec.List && a.Kind != apispec.Map && !a.secretOutput && !strings.Contains(path, ".") {
				checks = append(checks, resource.TestCheckResourceAttrSet(address, path))
			}
		})
	}
	checks = append(checks, func(s *terraform.State) error {
		for address, r := range s.RootModule().Resources {
			for name, value := range r.Primary.Attributes {
				if value == sampleSecret {
					t.Errorf("%s: the secret %s is in the state", address, name)
				}
			}
		}
		return nil
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: config.String(),
			Check:  resource.ComposeAggregateTestCheckFunc(checks...),
		}},
	})
}

func TestDataSourceFilters(t *testing.T) {
	t.Parallel()
	f := newFakeAPI(t)
	members, costs := get("/members"), post("/billsCostExplorer")
	f.handle(apispec.IAM, members, func(fakeRequest) (int, any) {
		return http.StatusOK, object{"users": []any{object{"userId": "1", "email": "a@example.com"}}}
	})
	f.handle(apispec.Billing, costs, func(fakeRequest) (int, any) {
		return http.StatusOK, object{"totalCost": "1.5"}
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: f.providerConfig() + `
data "tidbcloudext_members" "test" {
  roles    = ["org:owner", "org:member"]
  order_by = "email desc"
}
data "tidbcloudext_billing_cost_explorer" "test" {
  filter = {
    time_range = { start_date = "2026-01-01", end_date = "2026-01-31" }
    projects   = ["1"]
  }
  groups = { group_by = ["service"], time_granularity = "day" }
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.tidbcloudext_members.test", "members.0.email", "a@example.com"),
				resource.TestCheckResourceAttr("data.tidbcloudext_billing_cost_explorer.test", "total_cost", "1.5"),
				func(*terraform.State) error {
					if got := fmt.Sprint(f.sent(apispec.IAM, members)[0].query); got != "map[orderBy:[email desc] pageSize:[100] roles:[org:owner org:member]]" {
						return fmt.Errorf("query = %s", got)
					}
					expectBody(t, f.sent(apispec.Billing, costs), object{
						"filter": object{"timeRange": object{"startDate": "2026-01-01", "endDate": "2026-01-31"}, "projects": []any{"1"}},
						"groups": object{"groupBy": []any{"service"}, "timeGranularity": "day"},
					})
					return nil
				},
			),
		}},
	})
}
