package apispec

import (
	"strings"
	"testing"
)

func TestSnakeCase(t *testing.T) {
	for name, want := range map[string]string{
		"clusterId":           "cluster_id",
		"vCpu":                "v_cpu",
		"s3Uri":               "s3_uri",
		"enableTidbExtension": "enable_tidb_extension",
		"ProjectID":           "project_id",
		"customerID":          "customer_id",
		"CCUs":                "cc_us",
		"storage_size_gib":    "storage_size_gib",
	} {
		if got := SnakeCase(name); got != want {
			t.Errorf("SnakeCase(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestMessages checks that all messages can be represented in Terraform.
func TestMessages(t *testing.T) {
	var check func(path string, fields []Field)
	check = func(path string, fields []Field) {
		names := map[string]bool{}
		for _, f := range fields {
			if names[f.Name] {
				t.Errorf("%s: two fields have the name %s", path, f.Name)
			}
			names[f.Name] = true
			check(path+"."+f.Name, f.Fields)
			if f.Elem != nil {
				check(path+"."+f.Name, f.Elem.Fields)
				if f.Elem.Kind == List || f.Elem.Kind == Map {
					t.Errorf("%s: nested collections are not supported", path)
				}
			}
			if strings.Contains(f.Description, "](#") {
				t.Errorf("%s.%s: relative link in %q", path, f.Name, f.Description)
			}
		}
	}
	for _, source := range Sources() {
		for path, operations := range Get(source.Service).Paths {
			for method, operation := range operations {
				name := strings.Join([]string{string(source.Service), method, path}, " ")
				check(name+" request", operation.Body())
				check(name+" response", operation.Result())
				check(name+" path", operation.Params("path"))
				check(name+" query", operation.Params("query"))
			}
		}
	}
}

func find(t *testing.T, fields []Field, names ...string) Field {
	t.Helper()
	for _, f := range fields {
		if f.Name != names[0] {
			continue
		}
		if len(names) == 1 {
			return f
		}
		if f.Elem != nil {
			return find(t, f.Elem.Fields, names[1:]...)
		}
		return find(t, f.Fields, names[1:]...)
	}
	t.Fatalf("field %v does not exist", names)
	return Field{}
}

// TestPeculiarities covers mistakes and special cases of the documents.
func TestPeculiarities(t *testing.T) {
	tidb := Get(Premium).Operation("POST", "/tidbs").Body()
	if f := find(t, tidb, "max_rcu"); f.Kind != Int64 || f.Wire != WireString {
		t.Errorf("max_rcu = %+v, want an integer that is a string in JSON", f)
	}
	if f := find(t, Get(IAM).Operation("POST", "/apikeys").Body(), "project_id"); f.Kind != String || f.Wire != WireNumber {
		t.Errorf("project_id = %+v, want an ID that is a number in JSON", f)
	}
	endpoint := Get(DataService).Operation("POST", "/v1beta1/dataApps/{dataAppId}/endpoints").Body()
	if f := find(t, endpoint, "params", "item_type"); f.Kind != String || len(f.Enum) != 3 {
		t.Errorf("item_type = %+v, want the enum that the type refers to", f)
	}
	dataApp := Get(DataService).Operation("PATCH", "/v1beta1/dataApps/{dataAppId}").Body()
	if f := find(t, dataApp, "description"); *f.MinLen != 0 || *f.MaxLen != 1000 {
		t.Errorf("description has the limits %d and %d, want 0 and 1000", *f.MinLen, *f.MaxLen)
	}
	changefeed := Get(Dedicated).Operation("POST", "/changefeeds").Body()
	if f := find(t, changefeed, "changefeed", "downstream_type"); f.Default != nil || !f.Required {
		t.Errorf("downstream_type = %+v, want a required field without a default", f)
	}
	// The costs of a service have three levels.
	bill := Get(Billing).Operation("GET", "/bills/{billedMonth}").Result()
	costs := find(t, bill, "summary_by_service", "service_costs", "service_costs")
	for _, f := range costs.Elem.Fields {
		if f.Name == "service_costs" {
			t.Error("the recursion does not end")
		}
	}
}

func TestDescriptions(t *testing.T) {
	d := &Document{reference: "https://example.com/"}
	got := d.cleanDescription("[Output Only] See [Get](#tag/a) and `networkInfo.sinkEndpointId`, `state`, `aws-us-west-2`.\n\n- a\n\n- b")
	want := "See [Get](https://example.com/#tag/a) and `network_info.sink_endpoint_id`, `state`, `aws-us-west-2`.\n- a\n- b"
	if got != want {
		t.Errorf("description = %q\nwant %q", got, want)
	}
}
