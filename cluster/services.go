package cluster

import (
	"fmt"

	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"

	"github.com/intentd/tools/schemagen"
	"github.com/intentd/tools/structured"
)

// Services are the services a run builds, loads and deploys, as Docker
// Compose's: a map keyed by name, in the order written. A service is an
// image at the least (the short form, its reference):
//
//	services:
//	  redis: redis:7
//	  api:
//	    build: { context: ./api }
//	    deploy: { ports: [8080] }
//	    dependsOn: [redis]
//	  include: ./services.yaml   # its services: merge in, here
//
// The key is the service's name: what dependsOn names, and its Deployment's
// and container's names by default. A forEach service's rows are
// <key>-<index>, or named by its name, a template (api-{{ .item.ref }}). The key include names files (one or a list) whose
// services: maps merge in at that place, each an entry with Include set
// until the caller expands it.
type Services []Service

// includeKey is the key that names include files among the services.
const includeKey = "include"

// UnmarshalYAML decodes the map, in order: each value an image reference or
// a service, named by its key.
func (s *Services) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: services is a map, keyed by name: api: { image: … }", value.Line)
	}
	out := Services{}
	for k := 0; k+1 < len(value.Content); k += 2 {
		key, node := value.Content[k], value.Content[k+1]
		if key.Value == includeKey {
			paths, err := includePaths(node)
			if err != nil {
				return fmt.Errorf("services.include: %w", err)
			}
			for _, p := range paths {
				out = append(out, Service{Include: p})
			}
			continue
		}
		svc, err := decodeService(key.Value, node)
		if err != nil {
			return fmt.Errorf("services.%s: %w", key.Value, err)
		}
		out = append(out, svc)
	}
	*s = out
	return nil
}

// includePaths are the files an include names: one, or a list.
func includePaths(node *yaml.Node) ([]string, error) {
	if node.Kind == yaml.ScalarNode {
		return []string{node.Value}, nil
	}
	raw, err := yaml.Marshal(node)
	if err != nil {
		return nil, err
	}
	var paths []string
	err = structured.StrictUnmarshal(raw, &paths)
	return paths, err
}

// decodeService decodes one service, named name. A forEach service's rows
// are named by its name, a template (api-{{ .item.ref }}), else
// <name>-<index>.
func decodeService(name string, node *yaml.Node) (Service, error) {
	if node.Kind == yaml.MappingNode {
		var named *yaml.Node
		forEach := false
		for k := 0; k+1 < len(node.Content); k += 2 {
			switch node.Content[k].Value {
			case "name":
				named = node.Content[k+1]
			case includeKey:
				return Service{}, fmt.Errorf("line %d: include goes beside the services (services.include), not in one", node.Content[k].Line)
			case "forEach":
				forEach = true
			}
		}
		switch {
		case named != nil && !forEach:
			return Service{}, fmt.Errorf("line %d: the key is its name: leave name out (name templates a forEach service's rows)", named.Line)
		case named != nil && !structured.IsTemplate(named.Value):
			return Service{}, fmt.Errorf("line %d: a forEach service's name templates its rows' names, as %s-{{ .item }}: one name would be every row's", named.Line, name)
		case forEach && named == nil:
			n := *node
			n.Content = append([]*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: name + "-{{ .index }}"},
			}, node.Content...)
			node = &n
		}
	}
	raw, err := yaml.Marshal(node)
	if err != nil {
		return Service{}, err
	}
	var svc Service
	if err := structured.StrictUnmarshal(raw, &svc); err != nil {
		return Service{}, err
	}
	if svc.ForEach == nil {
		svc.Name = name
	}
	return svc, nil
}

// JSONSchemaExtend is the map UnmarshalYAML decodes: each value an image
// reference or a service, and include.
func (Services) JSONSchemaExtend(s *jsonschema.Schema) {
	props := jsonschema.NewProperties()
	props.Set(includeKey, &jsonschema.Schema{
		Description: "Files whose services: maps merge in here.",
		AnyOf:       []*jsonschema.Schema{schemagen.Str("Path to a file"), {Type: "array", Items: schemagen.Str("Path to a file")}},
	})
	schemagen.Replace(s, &jsonschema.Schema{
		Type:                 "object",
		Properties:           props,
		AdditionalProperties: s.Items,
	})
}
