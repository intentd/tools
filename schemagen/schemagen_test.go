package schemagen_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/invopop/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/tools/schemagen"
)

type policy struct {
	FailurePolicy string   `yaml:"failurePolicy,omitempty"`
	Name          string   `yaml:"name,omitempty"`
	On            []string `yaml:"on,omitempty"`
}

func (policy) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.EnumProperty(s, "failurePolicy", "Fail", "Ignore")
	schemagen.EnumProperty(s, "on", "create", "update", "delete")
}

type renamed struct {
	Policy string `yaml:"policy,omitempty"`
}

func (renamed) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.EnumProperty(s, "failurePolicy", "Fail", "Ignore")
}

func TestEnumProperty(t *testing.T) {
	g := &schemagen.Generator{BaseURL: "https://example.test/", OutDir: t.TempDir(), Local: "github.com/intentd/tools/schemagen_test"}
	dst, err := g.Write("policy.json", "policy", &policy{})
	require.NoError(t, err)

	raw, err := os.ReadFile(dst)
	require.NoError(t, err)
	var doc struct {
		Defs map[string]struct {
			Properties map[string]map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))

	props := doc.Defs["policy"].Properties
	assert.Equal(t, []any{"Fail", "Ignore"}, props["failurePolicy"]["enum"])
	assert.Equal(t, []any{"string", "null"}, props["failurePolicy"]["type"], "an enum keeps its exact type")
	assert.Equal(t, []any{"string", "number", "boolean", "null"}, props["name"]["type"], "other strings still widen")

	items, _ := props["on"]["items"].(map[string]any)
	assert.Nil(t, props["on"]["enum"], "a list's enum is on its items")
	assert.Equal(t, []any{"create", "update", "delete"}, items["enum"])
	assert.Equal(t, "string", items["type"], "an item enum keeps its exact type")
}

func TestEnumPropertyMissing(t *testing.T) {
	g := &schemagen.Generator{BaseURL: "https://example.test/", OutDir: t.TempDir(), Local: "github.com/intentd/tools/schemagen_test"}
	assert.PanicsWithValue(t, `schemagen: EnumProperty("failurePolicy"): no such property`, func() {
		_, _ = g.Write("renamed.json", "renamed", &renamed{})
	})
}
