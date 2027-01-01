//go:build generate

// Package tools has the commands that generate the documentation.
package tools

import (
	_ "github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs"
)

// Format the examples for the documentation.
//go:generate terraform fmt -recursive ../examples/

// Generate the documentation.
//go:generate go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-dir .. -provider-name tidbcloudext
