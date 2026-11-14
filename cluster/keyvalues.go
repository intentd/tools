package cluster

import (
	"fmt"
	"strings"

	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"

	"github.com/intentd/tools/schemagen"
	"github.com/intentd/tools/structured"
)

// KeyValues are a service's labels or annotations, written as Compose
// writes them: a map, or a list of key=value.
//
//	labels: { tier: backend }
//	annotations: ["team=shop"]
type KeyValues map[string]string

// UnmarshalYAML decodes the map, or Compose's list of key=value.
func (l *KeyValues) UnmarshalYAML(value *yaml.Node) error {
	m, err := decodeKeyValues(value, func(kv string) (string, error) {
		return "", fmt.Errorf("%q: write key=value", kv)
	})
	*l = m
	return err
}

// EnvVars are a container's environment variables, as Compose's
// environment: a map, or a list of KEY=value. A bare KEY in the list takes
// its value as ${KEY} does: from the jig's env, else the environment jig
// runs in.
//
//	env: { LOG_LEVEL: debug }
//	env: [LOG_LEVEL=debug, API_TOKEN]
type EnvVars map[string]string

// UnmarshalYAML decodes the map, or Compose's list of KEY=value or KEY.
func (e *EnvVars) UnmarshalYAML(value *yaml.Node) error {
	m, err := decodeKeyValues(value, func(k string) (string, error) {
		return "${" + k + "}", nil
	})
	*e = m
	return err
}

// JSONSchemaExtend accepts Compose's list beside the map.
func (EnvVars) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.Accept(s, &jsonschema.Schema{Type: "array", Items: schemagen.Str("KEY=value, or KEY for its value in the environment")})
}

// decodeKeyValues decodes a map, or a list of key=value; bare is the value
// of a list entry with no =.
func decodeKeyValues(value *yaml.Node, bare func(string) (string, error)) (map[string]string, error) {
	raw, err := yaml.Marshal(value)
	if err != nil {
		return nil, err
	}
	if value.Kind != yaml.SequenceNode {
		var m map[string]string
		if err := structured.StrictUnmarshal(raw, &m); err != nil {
			return nil, err
		}
		return m, nil
	}
	var list []string
	if err := structured.StrictUnmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, kv := range list {
		k, v, ok := strings.Cut(kv, "=")
		if k == "" {
			return nil, fmt.Errorf("%q: write key=value", kv)
		}
		if !ok {
			if v, err = bare(k); err != nil {
				return nil, err
			}
		}
		out[k] = v
	}
	return out, nil
}

// JSONSchemaExtend accepts Compose's list beside the map.
func (KeyValues) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.Accept(s, &jsonschema.Schema{Type: "array", Items: schemagen.Str("key=value")})
}
