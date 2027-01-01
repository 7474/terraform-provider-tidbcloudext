// Command mirror writes the index of a provider network mirror for the
// releases of this repository. The index refers to the archives of the
// releases, so that it can be served as a static website. A page for people
// explains the installation.
//
// It reads releases as the GitHub API returns them from the standard input:
//
//	gh api --paginate repos/7474/terraform-provider-tidbcloudext/releases --jq '.[]' | go run ./internal/mirror DIRECTORY
//
// See https://developer.hashicorp.com/terraform/internals/provider-network-mirror-protocol.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/semver"
)

// address is the address of the provider in configurations.
const address = "registry.terraform.io/7474/tidbcloudext"

const repository = "https://github.com/7474/terraform-provider-tidbcloudext"

// cliConfig and configuration are the examples on the page. They are the same
// as in INSTALL.md.
const (
	cliConfig = `provider_installation {
  network_mirror {
    url     = "https://7474.github.io/terraform-provider-tidbcloudext/"
    include = ["registry.terraform.io/7474/tidbcloudext"]
  }
  direct {
    exclude = ["registry.terraform.io/7474/tidbcloudext"]
  }
}`
	configuration = `terraform {
  required_providers {
    tidbcloudext = {
      source  = "7474/tidbcloudext"
      version = "%s"
    }
  }
}

provider "tidbcloudext" {}

data "tidbcloudext_projects" "all" {}

output "projects" {
  value = data.tidbcloudext_projects.all.projects[*].name
}`
)

//go:embed page.html
var pageTemplate string

// page is the content of the page for people.
type page struct {
	Repository    string
	Latest        string
	CLIConfig     string
	Configuration string
	// Platforms are those of the latest version.
	Platforms []string
	Releases  []pageRelease
}

type pageRelease struct {
	Version   string
	URL       string
	Date      string
	Platforms []string
}

type release struct {
	TagName     string  `json:"tag_name"`
	URL         string  `json:"html_url"`
	PublishedAt string  `json:"published_at"`
	Draft       bool    `json:"draft"`
	Assets      []asset `json:"assets"`
}

type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
}

type index struct {
	Versions map[string]struct{} `json:"versions"`
}

type version struct {
	Archives map[string]archive `json:"archives"`
}

type archive struct {
	URL    string   `json:"url"`
	Hashes []string `json:"hashes,omitempty"`
}

var archiveName = regexp.MustCompile(`^terraform-provider-tidbcloudext_(.+)_([a-z0-9]+_[a-z0-9]+)\.zip$`)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: mirror DIRECTORY")
	}
	if err := write(os.Stdin, os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func write(releases io.Reader, dir string) error {
	versions := map[string]version{}
	var published []pageRelease
	decoder := json.NewDecoder(releases)
	for {
		var r release
		err := decoder.Decode(&r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("decoding the releases: %w", err)
		}
		if name, archives := archivesOf(r); len(archives) > 0 {
			versions[name] = version{Archives: archives}
			date, _, _ := strings.Cut(r.PublishedAt, "T")
			published = append(published, pageRelease{
				Version: name, URL: r.URL, Date: date, Platforms: slices.Sorted(maps.Keys(archives)),
			})
		}
	}
	if len(versions) == 0 {
		return errors.New("there are no releases with archives")
	}

	files := map[string]any{}
	all := index{Versions: map[string]struct{}{}}
	for name, v := range versions {
		all.Versions[name] = struct{}{}
		files[name+".json"] = v
	}
	files["index.json"] = all

	// GitHub Pages requires that everyone can read the files.
	target := filepath.Join(dir, filepath.FromSlash(address))
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	for name, content := range files {
		encoded, err := json.MarshalIndent(content, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(target, name), append(encoded, '\n'), 0o644); err != nil {
			return err
		}
	}
	return writePage(published, filepath.Join(dir, "index.html"))
}

// writePage writes the page with the instructions for the installation.
func writePage(published []pageRelease, name string) error {
	slices.SortFunc(published, func(a, b pageRelease) int { return semver.Compare("v"+b.Version, "v"+a.Version) })
	latest := published[0]
	for _, r := range published {
		if semver.Prerelease("v"+r.Version) == "" {
			latest = r
			break
		}
	}
	t, err := template.New("page").Parse(pageTemplate)
	if err != nil {
		return err
	}
	var content bytes.Buffer
	err = t.Execute(&content, page{
		Repository:    repository,
		Latest:        latest.Version,
		CLIConfig:     cliConfig,
		Configuration: fmt.Sprintf(configuration, latest.Version),
		Platforms:     latest.Platforms,
		Releases:      published,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(name, content.Bytes(), 0o644)
}

// archivesOf returns the version of a release and its archives by platform.
func archivesOf(r release) (string, map[string]archive) {
	name, isVersion := strings.CutPrefix(r.TagName, "v")
	if r.Draft || !isVersion {
		return "", nil
	}
	archives := map[string]archive{}
	for _, a := range r.Assets {
		match := archiveName.FindStringSubmatch(a.Name)
		if match == nil || match[1] != name {
			continue
		}
		entry := archive{URL: a.URL}
		if digest, ok := strings.CutPrefix(a.Digest, "sha256:"); ok {
			entry.Hashes = []string{"zh:" + digest}
		}
		archives[match[2]] = entry
	}
	return name, archives
}
