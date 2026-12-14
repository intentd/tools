package condition

import (
	"slices"
	"strings"

	"github.com/intentd/tools/duration"
)

// Condition is one test against a data map. Field is a dot-notation path
// (spec.environment, metadata.name, metrics.queueDepth), or an expression,
// and Compare says how its value must compare. A condition sets at most one
// comparison; with none it means exists.
type Condition struct {
	// Field — dot-notation path to the value tested, e.g. "spec.environment",
	// "metrics.queueDepth". An expression ({{ }} or ${ }) is resolved first.
	Field string `yaml:"field" validate:"required" json:"field"`

	// Compare is how the field's value must compare: one comparison.
	Compare `yaml:",inline"`

	// ── Time-based fields ──────────────────────────────────────────────────

	// Time — active when the current time is within the declared window.
	// After and Before are both optional; omit one for a half-open range.
	//   or:
	//     - time:
	//         after: "08:00"
	//         before: "20:00"
	Time *TimeWindow `yaml:"time,omitempty" json:"time,omitempty"`

	// DayOfWeek — active on the specified days of the week.
	//   or:
	//     - dayOfWeek:
	//         in: [Monday, Tuesday, Wednesday, Thursday, Friday]
	DayOfWeek *DayOfWeek `yaml:"dayOfWeek,omitempty" json:"dayOfWeek,omitempty"`

	// Cron — a standard cron expression (5-field) that defines when the
	// window opens. Duration defines how long the window stays open.
	// Without Duration, the window stays open until the next fire. Add Duration to close it sooner.
	Cron string `yaml:"cron,omitempty" json:"cron,omitempty"`

	// Duration — how long a cron-opened window remains active.
	Duration duration.Duration `yaml:"duration,omitempty" json:"duration,omitempty"`

	// Negate — when true, the result of this condition is inverted.
	// Applies to all condition types: field comparisons, time windows, dayOfWeek, cron.
	//
	//   when:
	//     - dayOfWeek:
	//         weekday: true
	//       negate: true   # passes on weekends
	Negate bool `yaml:"negate,omitempty" json:"negate,omitempty"`
}

type Conditions []Condition

// Expressions returns what in the condition can be written as an
// expression: its field, and the value it compares with when that is text.
func (c Condition) Expressions() []string {
	if operand := c.Operand(); operand != "" {
		return []string{c.Field, operand}
	}
	return []string{c.Field}
}

// Operator is how a condition's field is compared to its value.
type Operator string

const (
	// OpEquals — the value equals the condition's, compared as its type:
	// numbers as numbers, bools as bools, text as text.
	OpEquals Operator = "equals"

	// OpNotEquals — field value does not equal the condition value
	OpNotEquals Operator = "notEquals"

	// OpContains — field value contains the condition value as a substring
	OpContains Operator = "contains"

	// OpPrefix — field value starts with the condition value
	OpPrefix Operator = "prefix"

	// OpNotPrefix — field value does not start with the condition value
	OpNotPrefix Operator = "notPrefix"

	// OpSuffix — field value ends with the condition value
	OpSuffix Operator = "suffix"

	// OpNotSuffix — field value does not end with the condition value
	OpNotSuffix Operator = "notSuffix"

	// OpExists — the value is present: not absent, null or "".
	OpExists Operator = "exists"

	// OpNotExists — the value is absent, null or "".
	//   when:
	//     - field: status.phase
	//       notExists: true
	OpNotExists Operator = "notExists"

	// OpGt — field value is numerically greater than condition value
	OpGt Operator = "gt"

	// OpLt — field value is numerically less than condition value
	OpLt Operator = "lt"

	// OpGte — field value is numerically greater than or equal to condition value
	OpGte Operator = "gte"

	// OpLte — field value is numerically less than or equal to condition value
	OpLte Operator = "lte"

	// OpIn — the value equals one of a list. An empty entry matches an
	// absent value:
	//   when:
	//     - field: status.phase
	//       in: ["", Pending]   # absent or "Pending"
	OpIn Operator = "in"

	// OpNotIn — the value equals none of a list.
	OpNotIn Operator = "notIn"

	// OpNotContains — field value does not contain the condition value as a substring
	OpNotContains Operator = "notContains"

	// OpRegex — field value matches the condition value as an RE2 regular
	// expression. An invalid pattern fails the condition rather than
	// erroring, same as a non-numeric gt/lt value.
	OpRegex Operator = "regex"

	// OpBetween — the value is a number within an inclusive [min, max]:
	//   when:
	//     - field: spec.replicas
	//       between: [1, 10]
	OpBetween Operator = "between"

	// OpNotBetween — the value is a number outside an inclusive [min, max].
	OpNotBetween Operator = "notBetween"

	// OpUnique — no other object has the field's value, as the
	// UniquenessChecker in the data reports. Passes without one.
	OpUnique Operator = "unique"

	// OpEmpty — the field's value is empty, whatever its type: absent, null,
	// "", [] or {}. OpNotEmpty is the opposite.
	OpEmpty    Operator = "empty"
	OpNotEmpty Operator = "notEmpty"

	// OpTypeOf — field value has the FieldType given (typeOf: map).
	OpTypeOf Operator = "typeOf"
)

// ReadsText reports whether op compares text: contains, prefix, suffix,
// regex and their opposites.
func (op Operator) ReadsText() bool {
	switch op {
	case OpContains, OpNotContains, OpPrefix, OpNotPrefix, OpSuffix, OpNotSuffix, OpRegex:
		return true
	}
	return false
}

// FieldType is a value's type as typeOf names it: the names TypeOf returns.
type FieldType string

const (
	FieldTypeMap    FieldType = "map"
	FieldTypeSlice  FieldType = "slice"
	FieldTypeString FieldType = "string"
	FieldTypeNumber FieldType = "number"
	FieldTypeBool   FieldType = "bool"
	FieldTypeNull   FieldType = "null"
)

// FieldTypes is every FieldType, for validation and messages.
var FieldTypes = []FieldType{FieldTypeMap, FieldTypeSlice, FieldTypeString, FieldTypeNumber, FieldTypeBool, FieldTypeNull}

// IsValid reports whether t is one of FieldTypes.
func (t FieldType) IsValid() bool { return slices.Contains(FieldTypes, t) }

func fieldTypeNames() string {
	out := make([]string, len(FieldTypes))
	for i, t := range FieldTypes {
		out[i] = string(t)
	}
	return strings.Join(out, ", ")
}

// TypeOf names v's type as decoded JSON or YAML holds it: map, slice,
// string, number, bool, null, or unknown.
func TypeOf(v interface{}) string {
	if v == nil {
		return "null"
	}
	switch v.(type) {
	case string:
		return "string"
	case float64, float32, int, int32, int64, uint, uint32, uint64:
		return "number"
	case bool:
		return "bool"
	case map[string]interface{}:
		return "map"
	case []interface{}:
		return "slice"
	default:
		return "unknown"
	}
}
