// Package schemas embeds the ACRP JSON Schemas and compiles them for
// validation in Go.
package schemas

import (
	"bytes"
	_ "embed"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed resolution.json
var resolutionJSON []byte

//go:embed substitution.json
var substitutionJSON []byte

// URLs are the schemas' $id values.
const (
	ResolutionURL   = "https://acrp.dev/2026-12-18/schemas/shopping/resolution.json"
	SubstitutionURL = "https://acrp.dev/2026-12-18/schemas/shopping/substitution.json"
)

// Validator checks documents against the ACRP schemas.
type Validator struct {
	resolution *jsonschema.Schema
	report     *jsonschema.Schema
}

// New compiles the embedded schemas, with format checks on.
func New() (*Validator, error) {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for url, raw := range map[string][]byte{ResolutionURL: resolutionJSON, SubstitutionURL: substitutionJSON} {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", url, err)
		}
		if err := c.AddResource(url, doc); err != nil {
			return nil, err
		}
	}
	res, err := c.Compile(ResolutionURL)
	if err != nil {
		return nil, err
	}
	rep, err := c.Compile(SubstitutionURL + "#/$defs/report")
	if err != nil {
		return nil, err
	}
	return &Validator{resolution: res, report: rep}, nil
}

// Resolution validates a case as JSON bytes.
func (v *Validator) Resolution(doc []byte) error { return validate(v.resolution, doc) }

// SubstitutionReport validates a substitution report as JSON bytes.
func (v *Validator) SubstitutionReport(doc []byte) error { return validate(v.report, doc) }

func validate(s *jsonschema.Schema, doc []byte) error {
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return err
	}
	return s.Validate(inst)
}
