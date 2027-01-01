package provider

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

func inputOf(kind apispec.Kind) *attribute {
	return &attribute{Field: apispec.Field{Name: "a", JSON: "a", Kind: kind}, optional: true, computed: true, inResponse: true}
}

func TestRefresh(t *testing.T) {
	list := inputOf(apispec.List)
	list.elem = &attribute{Field: apispec.Field{Kind: apispec.String}}
	timestamp := inputOf(apispec.String)
	timestamp.DateTime = true
	secret := inputOf(apispec.String)
	secret.inResponse = false
	secretOutput := &attribute{Field: apispec.Field{Kind: apispec.String}, computed: true, inResponse: true, secretOutput: true}
	optional := inputOf(apispec.String)
	optional.computed = false
	cleared := inputOf(apispec.Int64)
	cleared.clearWhenAbsent = true

	tests := map[string]struct {
		a               *attribute
		prior, response any
		importing       bool
		want            any
	}{
		"drift":                                    {inputOf(apispec.String), "a", "b", false, "b"},
		"the API omits an input":                   {inputOf(apispec.Bool), false, nil, false, false},
		"the absence of an input has a meaning":    {cleared, int64(1), nil, false, nil},
		"an optional value that is not configured": {optional, nil, "b", false, nil},
		"an import takes all values":               {optional, nil, "b", true, "b"},
		"another order":                            {list, []any{"a", "b"}, []any{"b", "a"}, false, []any{"a", "b"}},
		"another element":                          {list, []any{"a", "b"}, []any{"b", "c"}, false, []any{"b", "c"}},
		"the same time":                            {timestamp, "2026-01-02T03:04:05.9+09:00", "2026-01-01T18:04:05Z", false, "2026-01-02T03:04:05.9+09:00"},
		"another time":                             {timestamp, "2026-01-02T03:04:05Z", "2026-01-02T03:04:06Z", false, "2026-01-02T03:04:06Z"},
		"a masked input":                           {secret, "password", "****", false, "password"},
		"a masked output":                          {secretOutput, "key", "****1234", false, "key"},
		"a masked output after an import":          {secretOutput, nil, "****1234", true, nil},
		"labels of the API": {
			inputOf(apispec.Map), object{"a": "1"}, object{"a": "2", "b": "3", "tidb.cloud/project": "4"}, false, object{"a": "2", "b": "3"},
		},
		"an integer in a string": {inputOf(apispec.Int64), int64(1), "2", false, int64(2)},
		"a number as an ID":      {inputOf(apispec.String), "1", json.Number("9007199254740993"), false, "9007199254740993"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := test.a.refresh(test.prior, test.response, test.importing); !reflect.DeepEqual(got, test.want) {
				t.Errorf("refresh = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestEncode(t *testing.T) {
	fields := []apispec.Field{
		{Name: "limit", JSON: "limit", Kind: apispec.Int64, Wire: apispec.WireString},
		{Name: "project_id", JSON: "projectId", Kind: apispec.String, Wire: apispec.WireNumber},
		{Name: "password", JSON: "password", Kind: apispec.String},
		{Name: "port", JSON: "port", Kind: apispec.Int64, Required: true, Default: float64(4000)},
		{Name: "retries", JSON: "retries", Kind: apispec.Int64, Default: float64(3)},
		{Name: "state", JSON: "state", Kind: apispec.String, ReadOnly: true},
		{Name: "nested", JSON: "nested", Kind: apispec.List, Elem: &apispec.Field{Kind: apispec.Object, Fields: []apispec.Field{
			{Name: "is_enabled", JSON: "isEnabled", Kind: apispec.Bool},
		}}},
		{Name: "empty", JSON: "empty", Kind: apispec.Object},
	}
	got, err := json.Marshal(encode(fields, object{
		"limit": int64(5), "project_id": "0", "password_wo": "secret", "state": "x", "empty": object{},
		"nested": []any{object{"is_enabled": false}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"empty":{},"limit":"5","nested":[{"isEnabled":false}],"password":"secret","port":4000,"projectId":0}`
	if string(got) != want {
		t.Errorf("encode = %s\nwant %s", got, want)
	}
}

func TestPlanUpdate(t *testing.T) {
	text := func(name string, change func(*attribute)) *attribute {
		a := inputOf(apispec.String)
		a.Name = name
		change(a)
		return a
	}
	as := attributes{
		text("name", func(*attribute) {}),
		text("region", func(a *attribute) { a.forceNew = true }),
		text("labels", func(a *attribute) { a.immutable = true }),
		text("password", func(a *attribute) { a.inResponse, a.computed, a.immutable = false, false, true }),
		text("id", func(a *attribute) { a.optional, a.stable = false, true }),
		text("state", func(a *attribute) { a.optional = false }),
	}
	state := object{"name": "a", "region": "r", "labels": "l", "password": nil, "id": "1", "state": "ACTIVE"}
	// The framework marks computed values that are not configured.
	plan := object{"name": "b", "region": unknown, "labels": unknown, "password": nil, "id": unknown, "state": unknown}

	got := as.planUpdate(object{"name": "b"}, plan, state)
	want := object{"name": "b", "region": "r", "labels": "l", "password": nil, "id": "1", "state": unknown}
	if !reflect.DeepEqual(got.value, want) || got.replace != nil || got.immutable != nil {
		t.Errorf("plan = %+v, want %v", got, want)
	}

	plan["name"] = "a"
	if got := as.planUpdate(object{"name": "a"}, plan, state); !reflect.DeepEqual(got.value, state) {
		t.Errorf("plan = %v without a change, want the state", got.value)
	}

	config := object{"region": "s", "labels": "m", "password": "p"}
	got = as.planUpdate(config, object{"region": "s", "labels": "m", "password": "p"}, state)
	// The password is not known after an import, so that it is not a change.
	if !reflect.DeepEqual(got.replace, []string{"region"}) || !reflect.DeepEqual(got.immutable, []string{"labels"}) {
		t.Errorf("replace = %v, immutable = %v", got.replace, got.immutable)
	}
}
