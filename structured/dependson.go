package structured

import (
	"fmt"
	"slices"
	"sort"

	"github.com/intentd/tools/schemagen"
	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"
)

// DependencyCondition is how far a dependency has to be before what
// depends on it goes ahead, or, reported, where one is. What each means is
// the user's: a workload started or healthy, a CRD's controller started or
// healthy.
type DependencyCondition string

const (
	// Conditions to wait for.
	DependencyConditionStarted DependencyCondition = "started"
	DependencyConditionHealthy DependencyCondition = "healthy"
	// States a dependency is reported in.
	DependencyConditionPending  DependencyCondition = "pending"
	DependencyConditionReady    DependencyCondition = "ready"
	DependencyConditionDegraded DependencyCondition = "degraded"
	DependencyConditionDeleted  DependencyCondition = "deleted"
)

// DependsOnCondition is the condition one dependency is waited for in.
type DependsOnCondition struct {
	// Condition is started (the default) or healthy.
	Condition DependencyCondition `yaml:"condition" json:"condition"`
}

// UnmarshalYAML reads a condition's name, or the struct, strictly.
//
//	database: healthy
//	database:
//	  condition: healthy
func (d *DependsOnCondition) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		d.Condition = DependencyCondition(value.Value)
		return nil
	case yaml.MappingNode:
		raw, err := yaml.Marshal(value)
		if err != nil {
			return err
		}
		type plain DependsOnCondition
		return StrictUnmarshal(raw, (*plain)(d))
	}
	return fmt.Errorf("dependsOn value must be a string or map, got kind %v", value.Kind)
}

// JSONSchemaExtend accepts the condition's name beside the object, as UnmarshalYAML does.
func (DependsOnCondition) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.Accept(s, schemagen.Str("started or healthy"))
}

// DependsOnMap is what something depends on, by name, each with the
// condition it is waited for in. A list, a map of names to conditions, or
// a map of names to the struct:
//
//	dependsOn: [database, queue]      # each: started
//	dependsOn:
//	  database: healthy
//	dependsOn:
//	  database:
//	    condition: healthy
type DependsOnMap map[string]DependsOnCondition

// UnmarshalYAML reads the three forms, each value strictly; a list's names
// are waited for started, as is a map's value without a condition.
func (m *DependsOnMap) UnmarshalYAML(value *yaml.Node) error {
	*m = make(DependsOnMap)
	switch value.Kind {
	case yaml.SequenceNode:
		for _, item := range value.Content {
			if item.Kind != yaml.ScalarNode {
				return fmt.Errorf("dependsOn: a list holds names")
			}
			(*m)[item.Value] = DependsOnCondition{Condition: DependencyConditionStarted}
		}
		return nil
	case yaml.MappingNode:
		for i := 0; i+1 < len(value.Content); i += 2 {
			key := value.Content[i].Value
			var cond DependsOnCondition
			if err := cond.UnmarshalYAML(value.Content[i+1]); err != nil {
				return fmt.Errorf("dependsOn[%s]: %w", key, err)
			}
			if cond.Condition == "" {
				cond.Condition = DependencyConditionStarted
			}
			(*m)[key] = cond
		}
		return nil
	}
	return fmt.Errorf("dependsOn must be a list or map")
}

// Validate reports a condition that is not one of allowed, by name.
func (m DependsOnMap) Validate(allowed ...DependencyCondition) []error {
	var errs []error
	for _, name := range m.Names() {
		if c := m[name].Condition; !slices.Contains(allowed, c) {
			errs = append(errs, fmt.Errorf("dependsOn[%s]: condition %q: one of %v", name, c, allowed))
		}
	}
	return errs
}

// JSONSchemaExtend is what UnmarshalYAML reads: a list of names, or a map
// of names to conditions.
func (DependsOnMap) JSONSchemaExtend(s *jsonschema.Schema) {
	// Each value written out here: Replace means the generator never visits
	// DependsOnCondition, so a $ref to it would point at nothing.
	condition := &jsonschema.Schema{AnyOf: []*jsonschema.Schema{
		schemagen.Str("The condition: started or healthy (where it is used says which apply)"),
		{
			Type:                 "object",
			Properties:           jsonschema.NewProperties(),
			AdditionalProperties: jsonschema.FalseSchema,
		},
	}}
	condition.AnyOf[1].Properties.Set("condition", schemagen.Str("started or healthy"))
	schemagen.Replace(s, &jsonschema.Schema{AnyOf: []*jsonschema.Schema{
		{Type: "array", Items: schemagen.Str("A name; waited for until it has started")},
		{Type: "object", AdditionalProperties: condition},
	}})
}

// Names returns the dependency names in sorted order.
func (m DependsOnMap) Names() []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ConditionHealthy reports whether name is waited for healthy.
func (m DependsOnMap) ConditionHealthy(name string) bool {
	cond, ok := m[name]
	return ok && cond.Condition == DependencyConditionHealthy
}

// ConditionStarted reports whether name is waited for started.
func (m DependsOnMap) ConditionStarted(name string) bool {
	cond, ok := m[name]
	return ok && cond.Condition == DependencyConditionStarted
}

// EqualMaps compares two DependsOnMaps by key and condition.
func EqualMaps(a, b DependsOnMap) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || av.Condition != bv.Condition {
			return false
		}
	}
	return true
}
