package main

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const releases = `
{"tag_name": "v0.0.2", "draft": true, "assets": [
  {"name": "terraform-provider-tidbcloudext_0.0.2_linux_amd64.zip", "browser_download_url": "https://example.com/draft.zip"}]}
{"tag_name": "v0.0.1", "html_url": "https://example.com/v0.0.1", "published_at": "2027-01-01T11:00:00Z", "assets": [
  {"name": "terraform-provider-tidbcloudext_0.0.1_linux_amd64.zip", "browser_download_url": "https://example.com/linux.zip", "digest": "sha256:aa"},
  {"name": "terraform-provider-tidbcloudext_0.0.1_darwin_arm64.zip", "browser_download_url": "https://example.com/darwin.zip", "digest": null},
  {"name": "terraform-provider-tidbcloudext_0.0.1_SHA256SUMS", "browser_download_url": "https://example.com/sums"}]}
{"tag_name": "docs", "assets": []}
{"tag_name": "v0.0.0", "assets": []}
`

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	if err := write(strings.NewReader(releases), dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"index.json": `{"versions":{"0.0.1":{}}}`,
		"0.0.1.json": `{"archives":{"darwin_arm64":{"url":"https://example.com/darwin.zip"},"linux_amd64":{"url":"https://example.com/linux.zip","hashes":["zh:aa"]}}}`,
	} {
		raw, err := os.ReadFile(filepath.Join(dir, "registry.terraform.io", "7474", "tidbcloudext", name))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(strings.Fields(string(raw)), ""); got != want {
			t.Errorf("%s = %s\nwant %s", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "registry.terraform.io", "7474", "tidbcloudext", "0.0.2.json")); !os.IsNotExist(err) {
		t.Error("the index has a draft")
	}
}

func TestPage(t *testing.T) {
	dir := t.TempDir()
	const input = `
{"tag_name": "v0.0.9", "published_at": "2027-01-09T00:00:00Z", "html_url": "https://example.com/9", "assets": [{"name": "terraform-provider-tidbcloudext_0.0.9_linux_amd64.zip"}]}
{"tag_name": "v0.1.0-rc1", "published_at": "2027-01-11T00:00:00Z", "html_url": "https://example.com/rc", "assets": [{"name": "terraform-provider-tidbcloudext_0.1.0-rc1_linux_amd64.zip"}]}
{"tag_name": "v0.0.10", "published_at": "2027-01-10T00:00:00Z", "html_url": "https://example.com/10", "assets": [{"name": "terraform-provider-tidbcloudext_0.0.10_linux_amd64.zip"}]}`
	if err := write(strings.NewReader(input), dir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	text := html.UnescapeString(string(raw))
	for _, want := range []string{"<strong>0.0.10</strong>", `version = "0.0.10"`, "https://example.com/rc", "2027-01-09"} {
		if !strings.Contains(text, want) {
			t.Errorf("the page does not contain %q", want)
		}
	}
	if strings.Index(text, "https://example.com/10") > strings.Index(text, "https://example.com/9") {
		t.Error("the versions are not in order")
	}
}

// TestGuideMatchesPage ensures that the page and INSTALL.md have the same
// examples.
func TestGuideMatchesPage(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "..", "INSTALL.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := regexp.MustCompile(`version = "[0-9.]+"`).ReplaceAllString(string(guide), `version = "%s"`)
	for _, example := range []string{cliConfig, configuration} {
		if !strings.Contains(text, "```terraform\n"+example+"\n```") {
			t.Errorf("INSTALL.md does not have the example of the page:\n%s", example)
		}
	}
}

func TestWriteWithoutReleases(t *testing.T) {
	if err := write(strings.NewReader(""), t.TempDir()); err == nil {
		t.Error("expected an error, so that an empty index is not published")
	}
}
