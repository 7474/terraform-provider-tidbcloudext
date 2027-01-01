// Command mirror writes the index of a provider network mirror for the
// releases of this repository. The index refers to the archives of the
// releases, so that it can be served as a static website.
//
// It reads releases as the GitHub API returns them from the standard input:
//
//	gh api --paginate repos/7474/terraform-provider-tidbcloudext/releases --jq '.[]' | go run ./internal/mirror DIRECTORY
//
// See https://developer.hashicorp.com/terraform/internals/provider-network-mirror-protocol.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// address is the address of the provider in configurations.
const address = "registry.terraform.io/7474/tidbcloudext"

const page = `<!DOCTYPE html>
<meta charset="utf-8">
<title>terraform-provider-tidbcloudext</title>
<p>This is a <a href="https://developer.hashicorp.com/terraform/internals/provider-network-mirror-protocol">network mirror</a>
for the <a href="https://github.com/7474/terraform-provider-tidbcloudext">Terraform provider tidbcloudext</a>.</p>
`

type release struct {
	TagName string  `json:"tag_name"`
	Draft   bool    `json:"draft"`
	Assets  []asset `json:"assets"`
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

	target := filepath.Join(dir, filepath.FromSlash(address))
	if err := os.MkdirAll(target, 0o750); err != nil {
		return err
	}
	for name, content := range files {
		encoded, err := json.MarshalIndent(content, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(target, name), append(encoded, '\n'), 0o600); err != nil {
			return err
		}
	}
	// GitHub Pages serves the files as they are with this marker.
	if err := os.WriteFile(filepath.Join(dir, ".nojekyll"), nil, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o600)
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
