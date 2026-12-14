package condition

import (
	"fmt"
	"strings"
)

// Compare is how a value is tested: one comparison, named by the field it
// sets. Values keep the type YAML gives them (max: 10, equals: true,
// in: [dev, prod]) and compare as that type. A Compare that sets none means
// exists. A condition, a validation rule and a text assertion embed it, so
// they compare the same way.
type Compare struct {
	// Equals passes when the value is this one: equals: 3, equals: true,
	// equals: web. Numbers compare as numbers, bools as bools.
	Equals any `yaml:"equals,omitempty" json:"equals,omitempty"`
	// NotEquals passes when the value is not this one.
	NotEquals any `yaml:"notEquals,omitempty" json:"notEquals,omitempty"`

	// Contains passes when the value's text contains this text.
	Contains string `yaml:"contains,omitempty" json:"contains,omitempty"`
	// NotContains passes when the value's text does not contain this text.
	NotContains string `yaml:"notContains,omitempty" json:"notContains,omitempty"`
	// Regex passes when the value's text matches this RE2 pattern.
	Regex string `yaml:"regex,omitempty" json:"regex,omitempty"`
	// Prefix passes when the value's text starts with this text.
	Prefix string `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	// NotPrefix passes when the value's text does not start with this text.
	NotPrefix string `yaml:"notPrefix,omitempty" json:"notPrefix,omitempty"`
	// Suffix passes when the value's text ends with this text.
	Suffix string `yaml:"suffix,omitempty" json:"suffix,omitempty"`
	// NotSuffix passes when the value's text does not end with this text.
	NotSuffix string `yaml:"notSuffix,omitempty" json:"notSuffix,omitempty"`

	// GreaterThan passes when the value is a number above this one.
	GreaterThan any `yaml:"greaterThan,omitempty" json:"greaterThan,omitempty"`
	// LessThan passes when the value is a number below this one.
	LessThan any `yaml:"lessThan,omitempty" json:"lessThan,omitempty"`
	// Min passes when the value is a number at least this one.
	Min any `yaml:"min,omitempty" json:"min,omitempty"`
	// Max passes when the value is a number at most this one.
	Max any `yaml:"max,omitempty" json:"max,omitempty"`
	// Between passes when the value is a number inside [min, max], inclusive.
	Between []any `yaml:"between,omitempty" json:"between,omitempty"`
	// NotBetween passes when the value is a number outside [min, max].
	NotBetween []any `yaml:"notBetween,omitempty" json:"notBetween,omitempty"`

	// In passes when the value equals one of these: in: [dev, prod].
	In []any `yaml:"in,omitempty" json:"in,omitempty"`
	// NotIn passes when the value equals none of these.
	NotIn []any `yaml:"notIn,omitempty" json:"notIn,omitempty"`

	// TypeOf passes when the value has this type: map, slice, string,
	// number, bool or null.
	TypeOf FieldType `yaml:"typeOf,omitempty" json:"typeOf,omitempty"`

	// Exists, when true, passes when the value is present: not absent, null
	// or "". false is notExists: true.
	Exists *bool `yaml:"exists,omitempty" json:"exists,omitempty"`
	// NotExists, when true, passes when the value is absent, null or "".
	// false is exists: true.
	NotExists *bool `yaml:"notExists,omitempty" json:"notExists,omitempty"`
	// Empty, when true, passes when the value is empty whatever its type:
	// absent, null, "", [] or {}. false is notEmpty: true.
	Empty *bool `yaml:"empty,omitempty" json:"empty,omitempty"`
	// NotEmpty, when true, passes when the value is not empty, as Empty
	// means it. false is empty: true.
	NotEmpty *bool `yaml:"notEmpty,omitempty" json:"notEmpty,omitempty"`
	// Unique, when true, passes when no other object has the same value.
	// Always passes where no UniquenessChecker is in the data.
	Unique *bool `yaml:"unique,omitempty" json:"unique,omitempty"`
}

// Comparison is one way a value is compared (equals: x, min: 3,
// unique: true, …): its YAML name and the operator it runs.
type Comparison struct {
	Name string
	Op   Operator
}

// flags are the comparisons set with a bool: they take no value. false means
// the opposite where there is one (exists: false is notExists: true, empty:
// false is notEmpty: true, and the reverse); unique: false means nothing.
var flags = []Comparison{
	{"exists", OpExists},
	{"notExists", OpNotExists},
	{"empty", OpEmpty},
	{"notEmpty", OpNotEmpty},
	{"unique", OpUnique},
}

// opposites are the flags whose false is another flag.
var opposites = map[Operator]Comparison{
	OpExists:    {"notExists", OpNotExists},
	OpNotExists: {"exists", OpExists},
	OpEmpty:     {"notEmpty", OpNotEmpty},
	OpNotEmpty:  {"empty", OpEmpty},
}

// comparisons take a value. min and max are inclusive bounds; greaterThan and
// lessThan are strict.
var comparisons = []Comparison{
	{"equals", OpEquals},
	{"notEquals", OpNotEquals},
	{"prefix", OpPrefix},
	{"notPrefix", OpNotPrefix},
	{"suffix", OpSuffix},
	{"notSuffix", OpNotSuffix},
	{"contains", OpContains},
	{"notContains", OpNotContains},
	{"regex", OpRegex},
	{"greaterThan", OpGt},
	{"lessThan", OpLt},
	{"min", OpGte},
	{"max", OpLte},
	{"between", OpBetween},
	{"notBetween", OpNotBetween},
	{"in", OpIn},
	{"notIn", OpNotIn},
	{"typeOf", OpTypeOf},
}

// Comparisons returns every comparison, flags first.
func Comparisons() []Comparison {
	return append(append([]Comparison{}, flags...), comparisons...)
}

// ComparisonNames returns every comparison's name, flags first, for messages
// that list them.
func ComparisonNames() []string { return Names(Comparisons()) }

// Names returns the names of set.
func Names(set []Comparison) []string {
	out := make([]string, len(set))
	for i, c := range set {
		out[i] = c.Name
	}
	return out
}

// flag is the flag named name, nil when unset.
func (c Compare) flag(name string) *bool {
	switch name {
	case "exists":
		return c.Exists
	case "notExists":
		return c.NotExists
	case "empty":
		return c.Empty
	case "notEmpty":
		return c.NotEmpty
	case "unique":
		return c.Unique
	}
	return nil
}

// Value is the value of the comparison named name, nil when unset.
func (c Compare) Value(name string) any {
	var v any
	switch name {
	case "equals":
		v = c.Equals
	case "notEquals":
		v = c.NotEquals
	case "contains":
		v = c.Contains
	case "notContains":
		v = c.NotContains
	case "regex":
		v = c.Regex
	case "prefix":
		v = c.Prefix
	case "notPrefix":
		v = c.NotPrefix
	case "suffix":
		v = c.Suffix
	case "notSuffix":
		v = c.NotSuffix
	case "greaterThan":
		v = c.GreaterThan
	case "lessThan":
		v = c.LessThan
	case "min":
		v = c.Min
	case "max":
		v = c.Max
	case "between":
		v = list(c.Between)
	case "notBetween":
		v = list(c.NotBetween)
	case "in":
		v = list(c.In)
	case "notIn":
		v = list(c.NotIn)
	case "typeOf":
		v = string(c.TypeOf)
	}
	if s, ok := v.(string); ok && s == "" {
		return nil
	}
	return v
}

// list is l as a value, nil when unset.
func list(l []any) any {
	if l == nil {
		return nil
	}
	return l
}

// Declared returns the comparisons c sets, in table order: a flag set true,
// the opposite of exists, notExists, empty or notEmpty set false, a
// comparison with a value. exists: false and notExists: true are one.
func (c Compare) Declared() []Comparison {
	var out []Comparison
	seen := map[Operator]bool{}
	add := func(x Comparison) {
		if !seen[x.Op] {
			seen[x.Op] = true
			out = append(out, x)
		}
	}
	for _, f := range flags {
		switch b := c.flag(f.Name); {
		case b == nil:
		case *b:
			add(f)
		default:
			if o, ok := opposites[f.Op]; ok {
				add(o)
			}
		}
	}
	for _, x := range comparisons {
		if c.Value(x.Name) != nil {
			add(x)
		}
	}
	return out
}

// DeclaredNames returns the names of the comparisons c sets; a valid Compare
// sets at most one.
func (c Compare) DeclaredNames() []string { return Names(c.Declared()) }

// Resolve returns the one comparison c sets and its value; exists when it
// sets none. Check rejects more than one, so the first wins only for an
// unchecked Compare.
func (c Compare) Resolve() (Comparison, any) {
	if set := c.Declared(); len(set) > 0 {
		return set[0], c.Value(set[0].Name)
	}
	return Comparison{"exists", OpExists}, nil
}

// Operand returns the value c compares with when it is text: what may be
// written as an expression and resolved before comparing. "" otherwise.
func (c Compare) Operand() string {
	_, v := c.Resolve()
	s, _ := v.(string)
	return s
}

// Check reports a Compare that sets more than one comparison, a list or map
// where one value belongs, a range that isn't two values, or a typeOf that is
// not a type.
func (c Compare) Check() error {
	set := c.Declared()
	if len(set) > 1 {
		return fmt.Errorf("declares %s: a condition compares one way. Split it into several conditions "+
			"under when (all must hold) or or (one must hold)", strings.Join(Names(set), " and "))
	}
	for _, name := range []string{"equals", "notEquals", "greaterThan", "lessThan", "min", "max"} {
		switch c.Value(name).(type) {
		case []any, map[string]any:
			return fmt.Errorf("%s takes one value: a number, a bool or text", name)
		}
	}
	for name, r := range map[string][]any{"between": c.Between, "notBetween": c.NotBetween} {
		if r != nil && len(r) != 2 {
			return fmt.Errorf("%s takes two numbers: [min, max]", name)
		}
	}
	if c.TypeOf != "" && !c.TypeOf.IsValid() {
		return fmt.Errorf("typeOf %q is not a type: use one of %s", c.TypeOf, fieldTypeNames())
	}
	return nil
}
