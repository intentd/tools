package assert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/intentd/tools/command"
	"github.com/intentd/tools/condition"
	"github.com/intentd/tools/structured"
	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"
)

// Assertions checks a step's output: one comparison inline, a list under
// text, path-scoped ones under json. All must hold, checked in that order.
type Assertions struct {
	TextAssertion `yaml:",inline"`
	// Text — comparisons on the output, in order.
	Text TextAssertions `yaml:"text,omitempty"`
	// JSON — comparisons on values in JSON output, by dot path.
	JSON JSONAssertions `yaml:"json,omitempty"`
	// Match — what the JSON output must contain, in its own shape: every
	// key given there and matching, lists element by element, a literal
	// equal, a ${ … } or {{ … }} value an expression that must be true. It
	// is checked as the json: assertions MatchAssertions makes of it.
	Match map[string]any `yaml:"match,omitempty"`
}

// Empty reports whether no assertion is set.
func (a Assertions) Empty() bool {
	return a.TextAssertion.empty() && a.Text.empty() && a.JSON.empty() && len(a.Match) == 0
}

// HasText reports whether a text: list is set.
func (a Assertions) HasText() bool { return !a.Text.empty() }

// HasJSON reports whether a json: list is set.
func (a Assertions) HasJSON() bool { return !a.JSON.empty() }

// Check returns the first failing assertion, nil when all hold. Only the
// forms declared run.
func (a Assertions) Check(output string) error {
	if !a.TextAssertion.empty() {
		if err := a.TextAssertion.check(output); err != nil {
			return err
		}
	}
	if !a.Text.empty() {
		if err := a.Text.check(output); err != nil {
			return err
		}
	}
	if !a.JSON.empty() {
		if err := a.JSON.check(output); err != nil {
			return err
		}
	}
	if len(a.Match) > 0 {
		if err := MatchAssertions(a.Match).check(output); err != nil {
			return fmt.Errorf("match: %w", err)
		}
	}
	return nil
}

// TextAssertion compares an output, trimmed, by the condition operators.
// Each comparison set must hold.
type TextAssertion struct {
	// Equals — the output is exactly this text.
	Equals string `yaml:"equals,omitempty"`
	// NotEquals — the output is not this text.
	NotEquals string `yaml:"notEquals,omitempty"`
	// Prefix — the output starts with this text.
	Prefix string `yaml:"prefix,omitempty"`
	// NotPrefix — the output does not start with this text.
	NotPrefix string `yaml:"notPrefix,omitempty"`
	// Suffix — the output ends with this text.
	Suffix string `yaml:"suffix,omitempty"`
	// NotSuffix — the output does not end with this text.
	NotSuffix string `yaml:"notSuffix,omitempty"`
	// Contains — the output contains this text.
	Contains string `yaml:"contains,omitempty"`
	// NotContains — the output does not contain this text.
	NotContains string `yaml:"notContains,omitempty"`
	// Regex — the output matches this RE2 pattern.
	Regex string `yaml:"regex,omitempty"`
	// GreaterThan — the output, as a number, is above this one (strict).
	GreaterThan string `yaml:"greaterThan,omitempty"`
	// LessThan — the output, as a number, is below this one (strict).
	LessThan string `yaml:"lessThan,omitempty"`
	// Min — the output, as a number, is at least this.
	Min string `yaml:"min,omitempty"`
	// Max — the output, as a number, is at most this.
	Max string `yaml:"max,omitempty"`
	// Between — the output, as a number, is inside an inclusive "min,max".
	Between string `yaml:"between,omitempty"`
	// NotBetween — the output, as a number, is outside an inclusive "min,max".
	NotBetween string `yaml:"notBetween,omitempty"`
	// In — the output is one of a comma-separated list.
	In string `yaml:"in,omitempty"`
	// NotIn — the output is none of a comma-separated list.
	NotIn string `yaml:"notIn,omitempty"`
	// Exists — true: the output is non-empty; false: it is empty.
	Exists *bool `yaml:"exists,omitempty"`
	// NotExists — true: the output is empty; false: it is non-empty.
	NotExists *bool `yaml:"notExists,omitempty"`
	// Expr — expressions that must each come out true (one line, or a
	// list): ${ … } is CEL, {{ … }} a template, both with KEL's functions.
	// value is what is asserted on (a number, boolean, list or map when it
	// is JSON, else the text); object is the whole document, when there is
	// one.
	Expr Exprs `yaml:"expr,omitempty"`
}

// Absent reports whether a asks for no output: exists: false or
// notExists: true.
func (a TextAssertion) Absent() bool {
	return (a.Exists != nil && !*a.Exists) || (a.NotExists != nil && *a.NotExists)
}

func (a TextAssertion) flagValues() map[string]*bool {
	return map[string]*bool{"exists": a.Exists, "notExists": a.NotExists}
}

func (a TextAssertion) values() map[string]string {
	return map[string]string{
		"equals": a.Equals, "notEquals": a.NotEquals,
		"prefix": a.Prefix, "notPrefix": a.NotPrefix,
		"suffix": a.Suffix, "notSuffix": a.NotSuffix,
		"contains": a.Contains, "notContains": a.NotContains,
		"regex":       a.Regex,
		"greaterThan": a.GreaterThan, "lessThan": a.LessThan,
		"min": a.Min, "max": a.Max,
		"between": a.Between, "notBetween": a.NotBetween,
		"in": a.In, "notIn": a.NotIn,
	}
}

// empty reports whether no comparison is set.
func (a TextAssertion) empty() bool {
	return len(a.Expr) == 0 && len(condition.Declared(a.flagValues(), a.values())) == 0
}

// check returns an error naming the first comparison output fails, nil when
// all hold. Evaluated by the same operators as conditions; an expression
// reads the output as value, parsed when it is JSON. When the output is a
// JSON document (a kubectl get's object, say), object is that document too,
// as it is under json:, so object always means the whole thing.
func (a TextAssertion) check(output string) error {
	value := structured.ParseJSON(output)
	var object any
	if _, text := value.(string); !text {
		object = value
	}
	return a.checkValue(output, value, object)
}

// checkValue is check with value, the output as an expression reads it, and object,
// the whole document a json: path selected it from (nil otherwise).
func (a TextAssertion) checkValue(output string, value, object any) error {
	for _, e := range a.Expr {
		if err := checkExpr(e, value, object); err != nil {
			return err
		}
	}
	trimmed := strings.TrimSpace(output)
	data := map[string]interface{}{"output": trimmed}
	values := a.values()
	for _, c := range condition.Declared(a.flagValues(), values) {
		want := values[c.Name]
		if condition.Apply(c.Op, trimmed, want, data, "output") {
			continue
		}
		if want == "" {
			return fmt.Errorf("output %q fails %s", trimmed, c.Name)
		}
		return fmt.Errorf("output %q fails %s %q", trimmed, c.Name, want)
	}
	return nil
}

// AssertionNames returns the assertion fields a check can declare, in the
// comparison table's order.
func AssertionNames() []string {
	var a TextAssertion
	flagVals, values := a.flagValues(), a.values()
	var out []string
	for _, name := range condition.ComparisonNames() {
		_, isFlag := flagVals[name]
		_, isValue := values[name]
		if isFlag || isValue {
			out = append(out, name)
		}
	}
	return out
}

// JSONAssertion asserts on one value in a JSON document. Path selects the
// value (dot notation, e.g. ".totals.migrated" or ".kinds[0].crs[0].fields");
// the embedded assertions are evaluated against that value, exactly as
// they are against a command's stdout.
type JSONAssertion struct {
	// Path — dot path to the value to assert on, with optional [n] indexes.
	Path string `yaml:"path"`

	// Assert checks the extracted value: the same comparisons conditions use.
	TextAssertion `yaml:",inline"`

	// Capture saves the value at Path under this name once the checks
	// pass, for the checks after it to read as an env value
	// (${{ env.NAME }}). A capture alone asserts nothing.
	Capture string `yaml:"capture,omitempty"`
}

type JSONAssertions []JSONAssertion

func (a JSONAssertions) check(output string) error {
	if len(a) == 0 {
		return nil
	}
	var doc any
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		return fmt.Errorf("output is not valid JSON: %w", err)
	}
	for _, j := range a {
		v, _ := structured.LookupPath(doc, j.Path) // missing → nil → ""
		if err := j.TextAssertion.checkValue(structured.RenderJSONValue(v), v, doc); err != nil {
			return fmt.Errorf("json %s: %w", j.Path, err)
		}
	}
	return nil
}

// Captured returns the values a's captures save from output, by name; nil
// when a captures nothing or output isn't JSON.
func (a JSONAssertions) Captured(output string) map[string]string {
	var out map[string]string
	var doc any
	parsed := false
	for _, j := range a {
		if j.Capture == "" {
			continue
		}
		if !parsed {
			if err := json.Unmarshal([]byte(output), &doc); err != nil {
				return nil
			}
			parsed = true
		}
		v, _ := structured.LookupPath(doc, j.Path)
		if out == nil {
			out = map[string]string{}
		}
		out[j.Capture] = structured.RenderJSONValue(v)
	}
	return out
}

// empty reports whether no JSON assertion is set.
func (a JSONAssertions) empty() bool {
	return len(a) == 0
}

// TextAssertions is a list of comparisons on one output. All must hold.
type TextAssertions []TextAssertion

// check returns the first failure, prefixed with its index.
func (a TextAssertions) check(out string) error {
	for i, assertion := range a {
		if err := assertion.check(out); err != nil {
			return fmt.Errorf("text[%d]: %w", i, err)
		}
	}
	return nil
}

// empty reports whether no text assertion is set.
func (a TextAssertions) empty() bool {
	return len(a) == 0
}

// Extractor selects one value from a command's output before assertions run.
// At most one field should be set; they are mutually exclusive modes.
type Extractor struct {
	// JSONPath selects one value from JSON output by dot path (in-process).
	JSONPath string `yaml:"jsonPath,omitempty"`
	// JQ selects one value from JSON output with a jq expression (requires format: json and jq).
	JQ string `yaml:"jq,omitempty"`
	// YQ selects one value from YAML output with a yq expression (requires format: yaml yq).
	YQ string `yaml:"yq,omitempty"`
	// CountLines makes the value the number of output lines that match any
	// of these patterns, for equals:, min:, max: and the other number checks.
	// Plain text works as it is; RE2 symbols (^, $, |) are there when needed.
	CountLines Patterns `yaml:"countLines,omitempty"`
}

// IsSet reports whether any extractor is configured.
func (e Extractor) IsSet() bool {
	return e.JSONPath != "" || e.JQ != "" || e.YQ != "" || len(e.CountLines) > 0
}

// Validate reports a mistake in e: more than one extractor (each picks the
// value, so only one can), or a countLines pattern that doesn't compile.
func (e Extractor) Validate() error {
	set := 0
	for _, on := range []bool{e.JSONPath != "", e.JQ != "", e.YQ != "", len(e.CountLines) > 0} {
		if on {
			set++
		}
	}
	if set > 1 {
		return errors.New("jsonPath, jq, yq and countLines each pick the value: use only one")
	}
	_, err := e.CountLines.compile()
	return err
}

// countLines is how many lines of output match any of patterns.
func countLines(output string, patterns Patterns) (string, error) {
	res, err := patterns.compile()
	if err != nil {
		return "", err
	}
	n := 0
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSuffix(line, "\r")
		for _, re := range res {
			if re.MatchString(line) {
				n++
				break
			}
		}
	}
	return strconv.Itoa(n), nil
}

// Patterns are RE2 patterns: one, or a list.
type Patterns []string

// UnmarshalYAML reads one pattern or a list of them.
func (p *Patterns) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		*p = Patterns{value.Value}
		return nil
	case yaml.SequenceNode:
		out := make(Patterns, 0, len(value.Content))
		for _, n := range value.Content {
			if n.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: each entry is one pattern", n.Line)
			}
			out = append(out, n.Value)
		}
		*p = out
		return nil
	}
	return fmt.Errorf("line %d: one pattern, or a list of them", value.Line)
}

// JSONSchema is one pattern or a list of them.
func (Patterns) JSONSchema() *jsonschema.Schema {
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{
		{Type: "string"},
		{Type: "array", Items: &jsonschema.Schema{Type: "string"}},
	}}
}

// compile is p's patterns, compiled; an error names the one that fails.
func (p Patterns) compile() ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(p))
	for _, s := range p {
		re, err := regexp.Compile(s)
		if err != nil {
			return nil, fmt.Errorf("countLines %q: %w", s, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// ExtractRequest is the input to ApplyExtract: the raw output plus the
// extractor to apply. WorkDir is where jq/yq run, if needed.
type ExtractRequest struct {
	WorkDir   string
	Output    string
	Extractor Extractor
}

// ApplyExtract returns the value to assert on. JSONPath is tried first
// (in-process, no binary); JQ and YQ then shell out. With no extractor set,
// output is returned unchanged.
func ApplyExtract(ctx context.Context, req ExtractRequest) (string, error) {
	switch {
	case req.Extractor.JSONPath != "":
		var doc any
		if err := json.Unmarshal([]byte(req.Output), &doc); err != nil {
			return "", fmt.Errorf("jsonPath %q: output is not valid JSON: %w", req.Extractor.JSONPath, err)
		}
		v, _ := structured.LookupPath(doc, req.Extractor.JSONPath)
		return structured.RenderJSONValue(v), nil
	case req.Extractor.JQ != "":
		jq := req.Extractor.JQ
		if !strings.HasPrefix(jq, ".") {
			jq = "." + jq
		}
		c := command.Args("jq", "-r", jq)
		c.Dir, c.Stdin = req.WorkDir, req.Output
		out, err := command.Output(ctx, c)
		if err != nil {
			return "", fmt.Errorf("jq %q: %w\ninput: %s", jq, err, req.Output)
		}
		return out, nil
	case req.Extractor.YQ != "":
		yq := req.Extractor.YQ
		c := command.Args("yq", "e", yq, "-")
		c.Dir, c.Stdin = req.WorkDir, req.Output
		out, err := command.Output(ctx, c)
		if err != nil {
			return "", fmt.Errorf("yq %q: %w\ninput: %s", yq, err, req.Output)
		}
		return out, nil
	case len(req.Extractor.CountLines) > 0:
		return countLines(req.Output, req.Extractor.CountLines)
	default:
		return req.Output, nil
	}
}
