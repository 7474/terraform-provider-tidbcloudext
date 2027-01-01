// Command update downloads the published OpenAPI documents of the TiDB Cloud
// API and writes normalized copies to internal/apispec/specs.
//
// Only the parts that the provider uses are kept, in a stable order, so that a
// change of the API is a readable diff.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

type rawDocument struct {
	Host        string                                `json:"host"`
	BasePath    string                                `json:"basePath"`
	Paths       map[string]map[string]json.RawMessage `json:"paths"`
	Definitions map[string]*apispec.Schema            `json:"definitions"`
}

type rawOperation struct {
	Summary     string                     `json:"summary"`
	Description string                     `json:"description"`
	Parameters  []map[string]any           `json:"parameters"`
	Responses   map[string]json.RawMessage `json:"responses"`
}

func main() {
	log.SetFlags(0)
	dir := "internal/apispec/specs"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	for _, source := range apispec.Sources() {
		if err := update(source, dir); err != nil {
			log.Fatalf("%s: %s", source.Service, err)
		}
	}
}

func update(source apispec.Source, dir string) error {
	client := http.Client{Timeout: time.Minute}
	response, err := client.Get(source.URL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", source.URL, response.Status)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	doc, err := normalize(body)
	if err != nil {
		return err
	}

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", " ")
	if err := encoder.Encode(doc); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, string(source.Service)+".json"), out.Bytes(), 0o600)
}

// fixLimits converts limits that are written as strings to numbers.
func fixLimits(value any) {
	switch value := value.(type) {
	case map[string]any:
		for _, key := range []string{"minimum", "maximum"} {
			if text, ok := value[key].(string); ok {
				value[key] = json.Number(text)
			}
		}
		for _, v := range value {
			fixLimits(v)
		}
	case []any:
		for _, v := range value {
			fixLimits(v)
		}
	}
}

func normalize(body []byte) (*apispec.Document, error) {
	var untyped any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&untyped); err != nil {
		return nil, err
	}
	fixLimits(untyped)
	body, err := json.Marshal(untyped)
	if err != nil {
		return nil, err
	}

	var raw rawDocument
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	doc := &apispec.Document{
		Host:        raw.Host,
		BasePath:    raw.BasePath,
		Paths:       map[string]map[string]*apispec.Operation{},
		Definitions: map[string]*apispec.Schema{},
	}

	for path, operations := range raw.Paths {
		doc.Paths[path] = map[string]*apispec.Operation{}
		for method, rawOp := range operations {
			if method == "parameters" {
				return nil, fmt.Errorf("%s: parameters that are shared by operations are not supported", path)
			}
			operation, err := normalizeOperation(rawOp)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			doc.Paths[path][method] = operation
		}
	}

	// Keep only the definitions that are in use. This drops the error messages.
	var visit func(*apispec.Schema)
	visit = func(schema *apispec.Schema) {
		if schema == nil {
			return
		}
		for _, ref := range []string{schema.Ref, schema.Type} {
			name, isRef := strings.CutPrefix(ref, "#/definitions/")
			if !isRef || doc.Definitions[name] != nil {
				continue
			}
			doc.Definitions[name] = raw.Definitions[name]
			visit(raw.Definitions[name])
		}
		for _, s := range schema.AllOf {
			visit(s)
		}
		for _, s := range schema.Properties {
			visit(s)
		}
		visit(schema.Items)
		visit(schema.AdditionalProperties)
	}
	for _, operations := range doc.Paths {
		for _, operation := range operations {
			visit(operation.Response)
			for _, parameter := range operation.Parameters {
				visit(parameter.Schema)
			}
		}
	}
	return doc, nil
}

func normalizeOperation(raw json.RawMessage) (*apispec.Operation, error) {
	var op rawOperation
	if err := json.Unmarshal(raw, &op); err != nil {
		return nil, err
	}
	operation := &apispec.Operation{Summary: op.Summary, Description: op.Description}
	for _, p := range op.Parameters {
		in, _ := p["in"].(string)
		name, _ := p["name"].(string)
		required, _ := p["required"].(bool)
		delete(p, "required") // It is a boolean here, but a list in a schema.
		schema := any(p)
		if in == "body" {
			schema = p["schema"]
		}
		parameter := &apispec.Parameter{In: in, Name: name, Required: required, Schema: &apispec.Schema{}}
		encoded, err := json.Marshal(schema)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, parameter.Schema); err != nil {
			return nil, err
		}
		operation.Parameters = append(operation.Parameters, parameter)
	}
	for status, rawResponse := range op.Responses {
		if !strings.HasPrefix(status, "2") {
			continue
		}
		var response struct {
			Schema *apispec.Schema `json:"schema"`
		}
		if err := json.Unmarshal(rawResponse, &response); err != nil {
			return nil, err
		}
		operation.Response = response.Schema
	}
	return operation, nil
}
