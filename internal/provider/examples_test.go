package provider

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

var (
	// topLevelBlock matches a block up to the closing brace in the first column.
	topLevelBlock = regexp.MustCompile(`(?ms)^(\w+) "(\w+)"[^\n]*\{(\}|.*?^\})`)
	awsReference  = regexp.MustCompile(`aws_\w+\.tidb\.id`)
	variable      = regexp.MustCompile(`var\.\w+`)
)

// readExamples returns the examples in a directory as a single configuration,
// without variables and without the resources of other providers.
func readExamples(t *testing.T, kind, file string, want int) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "examples", kind, "*", file))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != want {
		t.Errorf("%d examples of %s, want %d", len(files), kind, want)
	}
	var b strings.Builder
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(selfContained(string(raw)))
	}
	return b.String()
}

// selfContained removes the variables and the resources of other providers.
func selfContained(config string) string {
	config = topLevelBlock.ReplaceAllStringFunc(config, func(block string) string {
		match := topLevelBlock.FindStringSubmatch(block)
		if match[1] == "variable" || strings.HasPrefix(match[2], "aws_") || strings.HasPrefix(match[2], "datadog_") {
			return ""
		}
		return block
	})
	config = awsReference.ReplaceAllString(config, `"vpce-1"`)
	return variable.ReplaceAllString(config, `"password"`)
}

// TestOperationsGuide plans the examples of OPERATIONS.md.
func TestOperationsGuide(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "..", "OPERATIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	var config strings.Builder
	for _, match := range regexp.MustCompile("(?s)```terraform\n(.*?)```").FindAllStringSubmatch(string(raw), -1) {
		config.WriteString(selfContained(match[1]))
	}

	f := newFakeAPI(t)
	bill := get("/bills/{billedMonth}")
	cost := "100"
	f.handle(apispec.Billing, bill, func(fakeRequest) (int, any) {
		return http.StatusOK, object{"overview": object{"totalCost": cost}}
	})
	f.handle(apispec.Premium, get("/changefeeds:listCCUs"), func(fakeRequest) (int, any) {
		return http.StatusOK, object{"ccus": []any{object{"name": "4ccu"}}}
	})
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{Config: f.providerConfig() + config.String(), PlanOnly: true, ExpectNonEmptyPlan: true},
			{
				PreConfig:   func() { cost = "50001" },
				Config:      f.providerConfig() + config.String(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("postcondition failed"),
			},
		},
	})
}

// TestExamples plans the examples of the documentation.
func TestExamples(t *testing.T) {
	t.Parallel()
	f := newFakeAPI(t)
	for _, d := range dataSourceDefinitions() {
		serveSample(f, d)
	}
	f.handle(apispec.MSP, post("/customerSignupUrl"), func(fakeRequest) (int, any) { return http.StatusOK, object{"customerSignupUrl": "url"} })
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config:   f.providerConfig() + readExamples(t, "resources", "resource.tf", len(resourceDefinitions())),
				PlanOnly: true, ExpectNonEmptyPlan: true,
			},
			{
				Config: f.providerConfig() + readExamples(t, "data-sources", "data-source.tf", len(dataSourceDefinitions())) +
					readExamples(t, "actions", "action.tf", len(actionDefinitions())) +
					readExamples(t, "ephemeral-resources", "ephemeral-resource.tf", len(ephemeralDefinitions())),
			},
		},
	})
}

// TestGuide ensures that RESOURCES.md mentions everything that the provider has.
func TestGuide(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "RESOURCES.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, sections, _ := strings.Cut(string(raw), "## データベース本体")
	resources, rest, _ := strings.Cut(sections, "## データソース")
	dataSources, actions, _ := strings.Cut(rest, "## アクション")
	check := func(section, kind, name string) {
		if !strings.Contains(section, "`"+name+"`") {
			t.Errorf("RESOURCES.md does not mention the %s %s", kind, name)
		}
	}
	for _, d := range resourceDefinitions() {
		check(resources, "resource", d.name)
	}
	for _, d := range dataSourceDefinitions() {
		check(dataSources, "data source", d.name)
	}
	for _, d := range actionDefinitions() {
		check(actions, "action", d.name)
	}
	for _, d := range ephemeralDefinitions() {
		check(actions, "ephemeral resource", d.name)
	}
}
