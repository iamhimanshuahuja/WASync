package config

import (
	"encoding/json"
	"os"
	"sort"
	"testing"
)

// The settings shape is a cross-language contract
// (packages/api-contracts/schemas/local-settings.schema.json). This test
// fails if Go and the schema drift apart, in keys or default values.
func TestSettingsMatchContract(t *testing.T) {
	b, err := os.ReadFile("../../../../packages/api-contracts/schemas/local-settings.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Defaults())
	var defaults map[string]any
	json.Unmarshal(raw, &defaults)

	var goKeys, schemaKeys []string
	for k := range defaults {
		goKeys = append(goKeys, k)
	}
	for k := range schema.Properties {
		schemaKeys = append(schemaKeys, k)
	}
	sort.Strings(goKeys)
	sort.Strings(schemaKeys)
	if len(goKeys) != len(schemaKeys) {
		t.Fatalf("keys differ:\n go:     %v\n schema: %v", goKeys, schemaKeys)
	}
	for i := range goKeys {
		if goKeys[i] != schemaKeys[i] {
			t.Fatalf("keys differ:\n go:     %v\n schema: %v", goKeys, schemaKeys)
		}
	}
	for k, prop := range schema.Properties {
		var p struct {
			Default any `json:"default"`
		}
		json.Unmarshal(prop, &p)
		if p.Default != defaults[k] {
			t.Errorf("%s: schema default %v != Go default %v", k, p.Default, defaults[k])
		}
	}
}

func TestValidate(t *testing.T) {
	s := Defaults()
	s.Host = "0.0.0.0"
	if s.Validate() == nil {
		t.Fatal("non-loopback host must be rejected")
	}
	if ValidatePort(80) == nil || ValidatePort(70000) == nil || ValidatePort(18765) != nil {
		t.Fatal("port validation")
	}
}
