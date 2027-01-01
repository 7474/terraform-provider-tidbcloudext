package provider

import (
	"fmt"
	"strings"
)

// The documentation warns about every secret, both at the attribute and in the
// description of its resource. The warnings follow from the attributes, so that
// none can be missing.

// schemaKind is what a schema is for. It determines where Terraform stores the
// values.
type schemaKind int

const (
	resourceSchema schemaKind = iota
	dataSourceSchema
	actionSchema
	ephemeralSchema
)

const (
	warnInState = "**Warning:** Terraform stores this value in plain text in the state."
	warnInPlan  = "**Warning:** Terraform stores this value in plain text in plan files, and shows it in plans unless it is from a sensitive variable."
	notStored   = "Terraform does not store this value."
)

// warnSecrets adds a warning to all secrets.
func warnSecrets(as attributes, kind schemaKind) attributes {
	as.walk(func(_ string, a *attribute) {
		switch {
		case !a.sensitive || a.writeOnly:
		case kind == ephemeralSchema:
			a.warning = notStored
		case kind == actionSchema:
			a.warning = warnInPlan
		case kind == resourceSchema && a.isInput():
			a.warning = fmt.Sprintf("**Warning:** Terraform stores this value in plain text in the state and in plan files. Use `%s` to avoid this.", a.Name+writeOnlySuffix)
		default:
			a.warning = warnInState
		}
	})
	return as
}

// secretsWarning returns the warning for the description of a schema, or an
// empty string if it has no secrets.
func secretsWarning(as attributes, kind schemaKind) string {
	var configured, returned []string
	as.walk(func(path string, a *attribute) {
		switch {
		case !a.sensitive || a.writeOnly:
		case a.isInput():
			configured = append(configured, "`"+path+"`")
		default:
			returned = append(returned, "`"+path+"`")
		}
	})

	var warnings []string
	if len(configured) > 0 {
		names := strings.Join(configured, ", ")
		if kind == actionSchema {
			warnings = append(warnings, fmt.Sprintf("~> **Warning: secrets.** Terraform stores the values of the following arguments in plain text in plan files: %s. "+
				"Plans show them as well, unless they are from a sensitive variable. Do not share plan files.", names))
		} else {
			warnings = append(warnings, fmt.Sprintf("~> **Warning: secrets.** Terraform stores the values of the following arguments in plain text in the state and in plan files: %s. "+
				"To avoid this, use their [write-only](https://developer.hashicorp.com/terraform/language/resources/ephemeral#write-only-arguments) variants with the suffix `%s`, which require Terraform 1.11 or later.", names, writeOnlySuffix))
		}
	}
	if len(returned) > 0 {
		names := strings.Join(returned, ", ")
		if kind == ephemeralSchema {
			warnings = append(warnings, fmt.Sprintf("-> Terraform does not store the following secrets: %s.", names))
		} else {
			warnings = append(warnings, fmt.Sprintf("~> **Warning: secrets.** Terraform stores the following values, which the API returns, in plain text in the state: %s. "+
				"This cannot be avoided. [Encrypt the state and restrict the access to it](https://developer.hashicorp.com/terraform/language/manage-sensitive-data).", names))
		}
	}
	return strings.Join(warnings, "\n\n")
}

// secretsOverview returns the warning for the description of the provider. It
// lists everything that stores secrets.
func secretsOverview() string {
	var writeOnly, always, inPlans []string
	for _, d := range resourceDefinitions() {
		hasInput, hasOutput := false, false
		d.attributes().walk(func(_ string, a *attribute) {
			hasInput = hasInput || (a.sensitive && a.isInput())
			hasOutput = hasOutput || (a.sensitive && !a.isInput())
		})
		name := "`tidbcloudext_" + d.name + "`"
		if hasInput {
			writeOnly = append(writeOnly, name)
		}
		if hasOutput {
			always = append(always, name)
		}
	}
	for _, d := range dataSourceDefinitions() {
		if secretsWarning(d.attributes(), dataSourceSchema) != "" {
			always = append(always, "`data.tidbcloudext_"+d.name+"`")
		}
	}
	for _, d := range actionDefinitions() {
		if secretsWarning(d.attributes(), actionSchema) != "" {
			inPlans = append(inPlans, "`action.tidbcloudext_"+d.name+"`")
		}
	}
	return "~> **Warning: secrets.** Terraform stores values in plain text in the state and in plan files. " +
		"[Encrypt the state and restrict the access to it](https://developer.hashicorp.com/terraform/language/manage-sensitive-data), and do not share plan files.\n\n" +
		"- Secrets in the state that write-only arguments avoid: " + strings.Join(writeOnly, ", ") + "\n" +
		"- Secrets in the state that cannot be avoided: " + strings.Join(always, ", ") + "\n" +
		"- Secrets in plan files: " + strings.Join(inPlans, ", ")
}
