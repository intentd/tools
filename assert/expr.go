package assert

import (
	"fmt"
	"strings"

	"cel.dev/cel-go/cel"

	"github.com/intentd/tools/resolver"
	"github.com/intentd/tools/structured"
	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"
)

// Exprs are expressions that must each come out true, checked one by one so
// a failure names the one that failed. Written as a list, or as one line
// alone: expr: '${ … }' is a list of one.
type Exprs []string

// UnmarshalYAML reads one expression or a list of them.
func (e *Exprs) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		*e = Exprs{value.Value}
		return nil
	case yaml.SequenceNode:
		out := make(Exprs, 0, len(value.Content))
		for _, n := range value.Content {
			if n.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: expr: each entry is one expression", n.Line)
			}
			out = append(out, n.Value)
		}
		*e = out
		return nil
	}
	return fmt.Errorf("line %d: expr: one expression, or a list of them", value.Line)
}

// JSONSchema is one expression or a list of them.
func (Exprs) JSONSchema() *jsonschema.Schema {
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{
		{Type: "string"},
		{Type: "array", Items: &jsonschema.Schema{Type: "string"}},
	}}
}

// exprVars are what an assertion's expression reads.
var exprVars = []string{"value", "object"}

// CheckExpr reports whether expr can run as an assertion's expression,
// without running it: ${ … } compiles as CEL with value and object, a
// {{ … }} template parses with KEL's functions. Anything else is an error:
// an expression is written in one of the two forms, as everywhere else.
func CheckExpr(expr string) error {
	if !structured.IsCEL(expr) && !structured.IsTemplate(expr) {
		return fmt.Errorf("expr %q: write ${ … } (CEL) or {{ … }} (a template)", expr)
	}
	return resolver.Check(expr, nil, exprVars)
}

// checkExpr evaluates expr with value and object, as tools' resolver does
// (CEL for ${ … }, a template for {{ … }}, KEL's functions in both); it
// must come out true.
func checkExpr(expr string, value, object any) error {
	if !structured.IsCEL(expr) && !structured.IsTemplate(expr) {
		return fmt.Errorf("expr %q: write ${ … } (CEL) or {{ … }} (a template)", expr)
	}
	r := resolver.NewWithFunctions(nil).
		WithCEL(cel.CrossTypeNumericComparisons(true)).
		With("value", structured.WholeNumbers(value)).
		With("object", structured.WholeNumbers(object))
	out, err := r.Resolve(expr)
	if err != nil {
		return fmt.Errorf("%s fails %s: %w", render(value), expr, err)
	}
	if strings.TrimSpace(out) != "true" {
		return fmt.Errorf("%s fails %s", render(value), expr)
	}
	return nil
}

// render is value as a message shows it.
func render(value any) string {
	if s, ok := value.(string); ok {
		return fmt.Sprintf("%q", s)
	}
	return structured.RenderJSONValue(value)
}
