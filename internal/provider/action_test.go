package provider

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

// actionArguments has the bodies of the actions that have one.
var actionArguments = map[string]string{
	"members_batch_update":                  `users = [{ user_id = "1", org_role = { rbac_role = "org:member" } }]`,
	"dedicated_cluster_reset_root_password": `root_password = "password"`,
	"tidb_reset_root_password":              `root_password = "password"`,
	"data_app_endpoint_test":                `args = [{ items = { limit = "2" } }]`,
}

// TestActions invokes every action. The state changes some time after the
// request.
func TestActions(t *testing.T) {
	t.Parallel()
	f := newFakeAPI(t)
	var config, names strings.Builder
	for _, d := range actionDefinitions() {
		if d.read != nil {
			// Actions share the operation to read an object.
			var states []string
			for _, field := range d.read.spec(d.service).Result() {
				for _, state := range field.Enum {
					if field.JSON == d.check.path && slices.Contains([]string{"PAUSED", "RUNNING", "ACTIVE", "CANCELED"}, state) {
						states = append(states, state)
					}
				}
			}
			polls := 0
			f.handle(d.service, d.read, func(fakeRequest) (int, any) {
				polls++
				return http.StatusOK, object{d.check.path: states[polls%len(states)]}
			})
		}
		f.handle(d.service, d.invoke, func(fakeRequest) (int, any) {
			switch d.name {
			case "members_batch_update":
				return http.StatusOK, object{"results": []any{object{"success": true, "userId": "1"}}}
			case "data_app_endpoint_test":
				return http.StatusOK, object{"data": object{"result": object{"code": 200, "rowCount": 1, "latency": "1ms"}}}
			}
			return http.StatusOK, object{}
		})
		fmt.Fprintf(&config, "action \"tidbcloudext_%s\" \"test\" {\n  config {\n", d.name)
		for _, name := range d.invoke.pathNames(d.rename) {
			fmt.Fprintf(&config, "    %s = \"1\"\n", name)
		}
		fmt.Fprintf(&config, "    %s\n  }\n}\n", actionArguments[d.name])
		fmt.Fprintf(&names, "action.tidbcloudext_%s.test, ", d.name)
	}
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: f.providerConfig() + config.String() + triggerActions(names.String()),
			Check: func(*terraform.State) error {
				for _, d := range actionDefinitions() {
					if got := f.count(d.service, d.invoke); got != 1 {
						t.Errorf("%s: %d requests, want 1", d.name, got)
					}
				}
				expectBody(t, f.sent(apispec.Premium, post("/tidbs/{tidbId}:resetRootPassword")), object{"rootPassword": "password"})
				return nil
			},
		}},
	})
}

func triggerActions(names string) string {
	return `
resource "terraform_data" "test" {
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [` + names + `]
    }
  }
}`
}

func TestActionFailures(t *testing.T) {
	tests := map[string]struct {
		action string
		setup  func(f *fakeAPI)
		want   string
	}{
		"a member is not updated": {
			action: "members_batch_update",
			setup: func(f *fakeAPI) {
				f.handle(apispec.IAM, post("/members/batchUpdate"), func(fakeRequest) (int, any) {
					return http.StatusOK, object{"results": []any{object{"success": false, "userId": "1", "error": object{"code": "E1", "message": "no such role"}}}}
				})
			},
			want: `member\s+1:\s+E1\s+no\s+such\s+role`,
		},
		"the endpoint returns an error": {
			action: "data_app_endpoint_test",
			setup: func(f *fakeAPI) {
				f.handle(apispec.DataService, post("/v1beta1/{endpoint.name}/test"), func(fakeRequest) (int, any) {
					return http.StatusOK, object{"data": object{"result": object{"code": 400, "message": "bad parameter"}}}
				})
			},
			want: `code\s+400:\s+bad\s+parameter`,
		},
		"the changefeed fails": {
			action: "tidb_changefeed_resume",
			setup: func(f *fakeAPI) {
				f.handle(apispec.Premium, post(changefeedResume), func(fakeRequest) (int, any) { return http.StatusOK, object{} })
				f.handle(apispec.Premium, get("/changefeeds/{changefeedId}"), func(fakeRequest) (int, any) {
					return http.StatusOK, object{"state": "FAILED", "error": "access denied"}
				})
			},
			want: `the\s+state\s+is\s+FAILED:\s+access\s+denied`,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeAPI(t)
			test.setup(f)
			arguments := actionArguments[test.action]
			for _, d := range actionDefinitions() {
				if d.name == test.action {
					for _, name := range d.invoke.pathNames(d.rename) {
						arguments += fmt.Sprintf("\n    %s = \"1\"", name)
					}
				}
			}
			resource.UnitTest(t, resource.TestCase{
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
				ProtoV6ProviderFactories: testProviders(),
				Steps: []resource.TestStep{{
					Config: f.providerConfig() +
						fmt.Sprintf("action \"tidbcloudext_%s\" \"test\" {\n  config {\n    %s\n  }\n}\n", test.action, arguments) +
						triggerActions("action.tidbcloudext_"+test.action+".test"),
					ExpectError: regexp.MustCompile(test.want),
				}},
			})
		})
	}
}

func TestEphemeralResources(t *testing.T) {
	t.Parallel()
	f := newFakeAPI(t)
	f.handle(apispec.MSP, post("/customerSignupUrl"), func(fakeRequest) (int, any) {
		return http.StatusOK, object{"customerSignupUrl": "https://example.com/signup", "expiredAt": "2026-01-02T03:04:05Z"}
	})
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_10_0)},
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"tidbcloudext": providerserver.NewProtocol6WithError(New("test")()),
			"echo":         echoprovider.NewProviderServer(),
		},
		Steps: []resource.TestStep{{
			Config: f.providerConfig() + `
ephemeral "tidbcloudext_msp_customer_signup_url" "test" {}
provider "echo" {
  data = ephemeral.tidbcloudext_msp_customer_signup_url.test
}
resource "echo" "test" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("customer_signup_url"), knownvalue.StringExact("https://example.com/signup")),
			},
		}},
	})
}
