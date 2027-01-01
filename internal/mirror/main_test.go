package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const releases = `
{"tag_name": "v0.0.2", "draft": true, "assets": [
  {"name": "terraform-provider-tidbcloudext_0.0.2_linux_amd64.zip", "browser_download_url": "https://example.com/draft.zip"}]}
{"tag_name": "v0.0.1", "assets": [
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

func TestWriteWithoutReleases(t *testing.T) {
	if err := write(strings.NewReader(""), t.TempDir()); err == nil {
		t.Error("expected an error, so that an empty index is not published")
	}
}
