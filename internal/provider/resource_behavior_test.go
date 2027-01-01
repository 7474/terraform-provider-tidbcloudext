package provider

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

const testTidb = `
resource "tidbcloudext_tidb" "test" {
  display_name = "%s"
  region_id    = "%s"
  service_plan = "Premium"
  %s
}
`

// newTidbAPI returns a server with the lifecycle of an instance.
func newTidbAPI(t *testing.T) (*fakeAPI, *fakeObjects, *resourceDefinition) {
	d := findResource(t, "tidb")
	f := newFakeAPI(t)
	o := &fakeObjects{definition: d, sparse: true, values: object{"state": "ACTIVE", "baselineRcu": "5000"}}
	o.serve(f)
	f.handle(d.service, d.resetPassword, func(fakeRequest) (int, any) { return http.StatusOK, object{} })
	return f, o, d
}

func TestReplacementAndRemoval(t *testing.T) {
	t.Parallel()
	f, o, _ := newTidbAPI(t)
	address := "tidbcloudext_tidb.test"
	expect := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
	}
	config := func(name, region, extra string) string {
		return f.providerConfig() + fmt.Sprintf(testTidb, name, region, extra)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{Config: config("test", "aws-us-east-1", "")},
			{
				// Another region requires another instance.
				Config: config("test", "aws-us-west-2", ""), ConfigPlanChecks: expect(plancheck.ResourceActionReplace),
			},
			{
				// An instance that was deleted elsewhere is created again.
				PreConfig:        func() { clear(o.objects) },
				Config:           config("test", "aws-us-west-2", ""),
				ConfigPlanChecks: expect(plancheck.ResourceActionCreate),
			},
			{
				// The API may keep deleted instances for some time.
				PreConfig: func() {
					for _, stored := range o.objects {
						stored["state"] = "DELETED"
					}
				},
				Config:           config("test", "aws-us-west-2", ""),
				ConfigPlanChecks: expect(plancheck.ResourceActionCreate),
			},
			{
				// A change that was made elsewhere is reverted.
				PreConfig: func() {
					for _, stored := range o.objects {
						stored["displayName"] = "elsewhere"
					}
				},
				Config:           config("test", "aws-us-west-2", ""),
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
			},
			{
				// Labels are not worth the loss of the data.
				Config:      config("test", "aws-us-west-2", `labels = { a = "b" }`),
				ExpectError: regexp.MustCompile("Attribute cannot be changed"),
			},
		},
	})
}

func TestWriteOnlyPassword(t *testing.T) {
	t.Parallel()
	f, _, d := newTidbAPI(t)
	config := func(password string, version int) string {
		return f.providerConfig() + fmt.Sprintf(testTidb, "test", "aws-us-east-1",
			fmt.Sprintf("root_password_wo = %q\n  root_password_wo_version = %d", password, version))
	}
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: config("password1", 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("tidbcloudext_tidb.test", "root_password"),
					resource.TestCheckNoResourceAttr("tidbcloudext_tidb.test", "root_password_wo"),
					func(*terraform.State) error {
						if got := f.sent(d.service, d.create)[0].body["rootPassword"]; got != "password1" {
							return fmt.Errorf("rootPassword = %v", got)
						}
						return nil
					},
				),
			},
			{
				// Terraform cannot detect a change without a new version.
				Config: config("password2", 1), PlanOnly: true,
			},
			{
				Config: config("password2", 2),
				Check: func(*terraform.State) error {
					expectBody(t, f.sent(d.service, d.resetPassword), object{"rootPassword": "password2"})
					return nil
				},
			},
		},
	})
}

func TestRestoreTidb(t *testing.T) {
	t.Parallel()
	f, o, d := newTidbAPI(t)
	restore := d.others[0]
	f.handle(d.service, restore, func(r fakeRequest) (int, any) {
		stored := object{"tidbId": "9", "state": "ACTIVE"}
		merge(stored, r.body["tidb"].(object))
		o.objects["9"] = stored
		return http.StatusOK, object{"tidb": stored}
	})
	source := `restore = { restore_mode = "PITR", source_tidb_id = "1", point_in_time = "2026-01-02T03:04:05Z" }`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: f.providerConfig() + fmt.Sprintf(testTidb, "test", "aws-us-east-1", source),
				Check: func(*terraform.State) error {
					expectBody(t, f.sent(d.service, restore), object{
						"restoreMode": "PITR", "sourceTidbId": "1", "pointInTime": "2026-01-02T03:04:05Z",
						"tidb": object{"displayName": "test", "regionId": "aws-us-east-1", "servicePlan": "Premium"},
					})
					return nil
				},
			},
			{
				// The argument is not needed after the creation.
				Config: f.providerConfig() + fmt.Sprintf(testTidb, "test", "aws-us-east-1", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("tidbcloudext_tidb.test", plancheck.ResourceActionUpdate),
				}},
			},
		},
	})
}

func TestImport(t *testing.T) {
	t.Parallel()
	f, o, _ := newTidbAPI(t)
	o.objects["5"] = object{
		"tidbId": "5", "displayName": "test", "regionId": "aws-us-east-1", "servicePlan": "Premium", "state": "ACTIVE",
		"labels": object{"tidb.cloud/organization": "1"}, "maxRcu": "10000",
	}
	config := f.providerConfig() + fmt.Sprintf(testTidb, "test", "aws-us-east-1", `root_password = "password"`)
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: config + "import {\n  to = tidbcloudext_tidb.test\n  identity = { tidb_id = \"5\" }\n}\n",
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					// The password is not known after an import. It must not replace the instance.
					plancheck.ExpectResourceAction("tidbcloudext_tidb.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("tidbcloudext_tidb.test", "tidb_id", "5"),
					resource.TestCheckResourceAttr("tidbcloudext_tidb.test", "max_rcu", "10000"),
				),
			},
			{
				ResourceName: "tidbcloudext_tidb.test", ImportState: true, ImportStateId: "6",
				ExpectError: regexp.MustCompile("Cannot import non-existent"),
			},
			{
				ResourceName: "tidbcloudext_tidb.test", ImportState: true, ImportStateId: "5/6",
				ExpectError: regexp.MustCompile(`must have the format "{tidb_id}"`),
			},
		},
	})
}

// TestFailedTask ensures that a task that fails is in the state, so that it
// can be destroyed or replaced.
func TestFailedTask(t *testing.T) {
	t.Parallel()
	d := findResource(t, "serverless_export")
	f := newFakeAPI(t)
	o := &fakeObjects{definition: d, sparse: true, values: object{"state": "FAILED", "reason": "access denied"}}
	o.serve(f)
	config := f.providerConfig() + `
resource "tidbcloudext_serverless_export" "test" {
  cluster_id          = "1"
  wait_for_completion = %t
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{Config: fmt.Sprintf(config, true), ExpectError: regexp.MustCompile(`the\s+state\s+is\s+FAILED:\s+access\s+denied`)},
			{
				Config: fmt.Sprintf(config, false),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("tidbcloudext_serverless_export.test", plancheck.ResourceActionReplace),
				}},
				Check: resource.TestCheckResourceAttr("tidbcloudext_serverless_export.test", "state", "FAILED"),
			},
		},
	})
}

func TestChangefeedUpdates(t *testing.T) {
	config := func(f *fakeAPI, capacity, table string) string {
		return f.providerConfig() + "resource \"tidbcloudext_tidb_changefeed\" \"test\" {\ntidb_id = \"1\"\nname = \"test\"\nchangefeed_capacity = \"" +
			capacity + "\"\n" + kafkaDownstream + table + "}\n"
	}
	serve := func(t *testing.T) (*fakeAPI, *fakeObjects, *resourceDefinition) {
		d := findResource(t, "tidb_changefeed")
		f := newFakeAPI(t)
		o := &fakeObjects{definition: d, sparse: true, values: object{"state": "RUNNING"}}
		o.serve(f)
		changefeedHandlers(f, o)
		return f, o, d
	}

	t.Run("a paused changefeed stays paused", func(t *testing.T) {
		t.Parallel()
		f, o, d := serve(t)
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders(),
			Steps: []resource.TestStep{
				{Config: config(f, "4ccu", tableConfig)},
				{
					PreConfig: func() { o.objects["1001"]["state"] = "PAUSED" },
					Config:    config(f, "4ccu", updatedTableConfig),
					Check: func(*terraform.State) error {
						if f.count(d.service, post(changefeedEdit)) != 1 || f.count(d.service, post(changefeedResume)) != 0 {
							return fmt.Errorf("the changefeed was resumed")
						}
						return nil
					},
				},
			},
		})
	})

	t.Run("a failed change resumes the changefeed", func(t *testing.T) {
		t.Parallel()
		f, o, d := serve(t)
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders(),
			Steps: []resource.TestStep{
				{Config: config(f, "4ccu", tableConfig)},
				{
					PreConfig: func() {
						f.handle(d.service, post(changefeedEdit), func(fakeRequest) (int, any) {
							return http.StatusBadRequest, object{"message": "invalid filter"}
						})
					},
					Config:      config(f, "4ccu", updatedTableConfig),
					ExpectError: regexp.MustCompile("invalid filter"),
				},
				{
					Config: config(f, "4ccu", tableConfig),
					Check: func(*terraform.State) error {
						if got := o.objects["1001"]["state"]; got != "RUNNING" {
							return fmt.Errorf("state = %v", got)
						}
						return nil
					},
				},
			},
		})
	})
}

// TestTaskIsNotRepeated ensures that differences in the record of a task do
// not start the task again.
func TestTaskIsNotRepeated(t *testing.T) {
	t.Parallel()
	d := findResource(t, "dedicated_import")
	f := newFakeAPI(t)
	o := &fakeObjects{definition: d, sparse: true, values: object{"state": "COMPLETED"}}
	o.serve(f)
	config := f.providerConfig() + `
resource "tidbcloudext_dedicated_import" "test" {
  cluster_id = "1"
  creation_details = {
    import_options = { file_type = "CSV" }
    source         = { type = "S3", s3 = { uri = "s3://bucket/%s", auth_type = "ROLE_ARN", role_arn = "arn" } }
  }
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{Config: fmt.Sprintf(config, "a")},
			{
				PreConfig: func() {
					merge(o.objects["1001"], object{"creationDetails": object{"source": object{"s3": object{"uri": "s3://bucket/a/"}}}})
				},
				Config: fmt.Sprintf(config, "a"), PlanOnly: true,
			},
			{
				Config: fmt.Sprintf(config, "b"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("tidbcloudext_dedicated_import.test", plancheck.ResourceActionReplace),
				}},
			},
		},
	})
}

// TestBackupOfDeletedInstance uses the operation of the organization if the
// instance does not exist anymore.
func TestBackupOfDeletedInstance(t *testing.T) {
	t.Parallel()
	d := findResource(t, "tidb_backup")
	f := newFakeAPI(t)
	o := &fakeObjects{definition: d, sparse: true}
	o.serve(f)
	lifecycleTests["tidb_backup"].setup(f, o)
	f.handle(d.service, d.delete, func(fakeRequest) (int, any) { return http.StatusNotFound, nil })
	f.handle(d.service, d.others[0], func(r fakeRequest) (int, any) {
		delete(o.objects, r.params[0])
		return http.StatusOK, object{}
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: f.providerConfig() + "resource \"tidbcloudext_tidb_backup\" \"test\" {\ntidb_id = \"1\"\nname = \"test\"\n}\n",
		}},
		CheckDestroy: func(*terraform.State) error {
			if len(o.objects) > 0 {
				return fmt.Errorf("the backup still exists")
			}
			return nil
		},
	})
}

func TestValidation(t *testing.T) {
	tests := map[string]struct{ config, want string }{
		"missing credentials": {
			`provider "tidbcloudext" {
  public_key = ""
}
data "tidbcloudext_projects" "test" {}`, "Missing credential",
		},
		"unknown service": {
			`provider "tidbcloudext" {
  public_key  = "a"
  private_key = "b"
  endpoints   = { other = "https://example.com" }
}
data "tidbcloudext_projects" "test" {}`, "Unknown service",
		},
		"plain HTTP": {
			`provider "tidbcloudext" {
  public_key  = "a"
  private_key = "b"
  endpoints   = { iam = "http://example.com" }
}
data "tidbcloudext_projects" "test" {}`, "must use https",
		},
		"conflicting capacities": {fmt.Sprintf(testTidb, "test", "a", "max_rcu = 1\nbaseline_rcu = 1"), "Invalid Attribute Combination"},
		"two passwords":          {fmt.Sprintf(testTidb, "test", "a", "root_password = \"password\"\nroot_password_wo = \"password\"\nroot_password_wo_version = 1"), "Invalid Attribute Combination"},
		"password without version": {
			fmt.Sprintf(testTidb, "test", "a", `root_password_wo = "password"`), "Invalid Attribute Combination",
		},
		"invalid enum":    {strings.Replace(fmt.Sprintf(testTidb, "test", "a", ""), "Premium", "Other", 1), "value must be one of"},
		"invalid name":    {fmt.Sprintf(testTidb, "-", "a", ""), "must match"},
		"invalid time":    {fmt.Sprintf(testTidb, "test", "a", `restore = { restore_mode = "PITR", point_in_time = "yesterday" }`), "Invalid timestamp"},
		"invalid timeout": {fmt.Sprintf(testTidb, "test", "a", `timeouts = { create = "soon" }`), "Invalid duration"},
		"missing secret": {
			`resource "tidbcloudext_serverless_import" "test" {
  cluster_id     = "1"
  import_options = { file_type = "CSV" }
  source         = { type = "S3", s3 = { uri = "s3://a", auth_type = "ACCESS_KEY", access_key = { id = "a" } } }
}`, "Invalid Attribute Combination",
		},
	}
	t.Setenv(publicKeyVariable, "public")
	t.Setenv(privateKeyVariable, "")
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
				ProtoV6ProviderFactories: testProviders(),
				Steps:                    []resource.TestStep{{Config: test.config, ExpectError: regexp.MustCompile(test.want), PlanOnly: true}},
			})
		})
	}
}

// TestRateLimit ensures that requests are repeated.
func TestRateLimit(t *testing.T) {
	t.Parallel()
	f := newFakeAPI(t)
	requests := 0
	f.handle(apispec.Billing, get("/billsCostExplorer/args"), func(fakeRequest) (int, any) {
		requests++
		if requests < 3 {
			return http.StatusTooManyRequests, object{"message": "too many requests"}
		}
		return http.StatusOK, object{"projects": []any{object{"id": "1"}}}
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{{
			Config: f.providerConfig() + `data "tidbcloudext_billing_cost_explorer_args" "test" {}`,
			Check:  resource.TestCheckResourceAttr("data.tidbcloudext_billing_cost_explorer_args.test", "projects.0.id", "1"),
		}},
	})
}
