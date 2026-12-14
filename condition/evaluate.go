package condition

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/intentd/tools/structured"
)

// Evaluator resolves an expression ({{ }} or ${ }) against the data being
// tested: a template's text, a CEL expression's typed value. ok is false on
// any error. nil turns expressions off.
type Evaluator func(expr string) (value any, ok bool)

// cronWindowsKey is where a caller that tracks cron windows puts their state:
// data[cronWindowsKey][cronExpr] = "true" or "false". Without it a cron
// condition is evaluated from the schedule alone.
const cronWindowsKey = "_cronWindows"

// Evaluate reports whether every condition in allOf passes and, when or is
// set, at least one of or does. Empty lists pass.
func Evaluate(data map[string]interface{}, allOf, or Conditions, eval Evaluator) bool {
	for _, c := range allOf {
		if !EvaluateOne(data, c, eval) {
			return false
		}
	}
	if len(or) == 0 {
		return true
	}
	for _, c := range or {
		if EvaluateOne(data, c, eval) {
			return true
		}
	}
	return false
}

// EvaluateOne evaluates one condition against data, inverted by Negate.
//
// A Field or comparison value written as a template is resolved by eval
// first. Time conditions (time, dayOfWeek, cron) read the wall clock, not
// data.
func EvaluateOne(data map[string]interface{}, c Condition, eval Evaluator) bool {
	result := evaluateOne(data, c, eval)
	if c.Negate {
		return !result
	}
	return result
}

func evaluateOne(data map[string]interface{}, c Condition, eval Evaluator) bool {
	if c.Time != nil || c.DayOfWeek != nil || c.Cron != "" {
		return clockHolds(data, c, time.Now())
	}
	cmp, expected := c.Resolve()

	// A comparison value written as an expression: equals: "{{ .spec.image }}".
	if s, ok := expected.(string); ok && structured.IsExpression(s) && eval != nil {
		if v, ok := eval(s); ok {
			expected = v
		}
	}

	// A field written as an expression is compared by its result; one that
	// fails to resolve fails, as a missing path does.
	if structured.IsExpression(c.Field) && eval != nil {
		actual, ok := eval(c.Field)
		if !ok {
			return false
		}
		return Apply(cmp.Op, actual, expected, data, c.Field)
	}
	return Apply(cmp.Op, NavigateRawPath(data, c.Field), expected, data, c.Field)
}

// Apply compares actual, the value at field in data, with expected by op,
// each as its type: numbers as numbers, bools as bools, lists and maps by
// their members. Text from a template compares as the number or bool the
// other side is. contains, prefix, suffix and regex read both as text. An
// absent value is 0 to the number comparisons; anything else that is not a
// number fails them. unique reads field from data.
func Apply(op Operator, actual, expected any, data map[string]interface{}, field string) bool {
	switch op {
	case OpExists:
		return !absent(actual)
	case OpNotExists:
		return absent(actual)
	case OpEmpty:
		return Empty(actual)
	case OpNotEmpty:
		return !Empty(actual)
	case OpEquals:
		return Equal(actual, expected)
	case OpNotEquals:
		return !Equal(actual, expected)
	case OpContains:
		return strings.Contains(Text(actual), Text(expected))
	case OpNotContains:
		return !strings.Contains(Text(actual), Text(expected))
	case OpRegex:
		re, err := regexp.Compile(Text(expected))
		if err != nil {
			return false
		}
		return re.MatchString(Text(actual))
	case OpPrefix:
		return strings.HasPrefix(Text(actual), Text(expected))
	case OpNotPrefix:
		return !strings.HasPrefix(Text(actual), Text(expected))
	case OpSuffix:
		return strings.HasSuffix(Text(actual), Text(expected))
	case OpNotSuffix:
		return !strings.HasSuffix(Text(actual), Text(expected))
	case OpGt, OpLt, OpGte, OpLte:
		a, ok := operand(actual)
		e, eok := Number(expected)
		if !ok || !eok {
			return false
		}
		switch op {
		case OpGt:
			return a > e
		case OpLt:
			return a < e
		case OpGte:
			return a >= e
		}
		return a <= e
	case OpIn, OpNotIn:
		in := false
		for _, m := range members(expected) {
			if Equal(actual, m) {
				in = true
				break
			}
		}
		return in == (op == OpIn)
	case OpBetween, OpNotBetween:
		r := members(expected)
		if len(r) != 2 {
			return false
		}
		lo, lok := Number(r[0])
		hi, hok := Number(r[1])
		a, ok := Number(actual)
		if !lok || !hok || !ok {
			return false
		}
		return (a >= lo && a <= hi) == (op == OpBetween)
	case OpUnique:
		return IsUnique(data, field, Text(actual))
	case OpTypeOf:
		return TypeOf(actual) == Text(expected)
	}
	return false
}

// Equal reports whether a and b are the same value: as numbers when either
// is one, as bools when either is one (text that reads as one counts), as
// text when both are, otherwise member by member. Absent equals "".
func Equal(a, b any) bool {
	if absent(a) || absent(b) {
		return absent(a) && absent(b)
	}
	if isNumber(a) || isNumber(b) {
		x, xok := Number(a)
		y, yok := Number(b)
		return xok && yok && x == y
	}
	if x, ok := a.(bool); ok {
		y, ok := boolOf(b)
		return ok && x == y
	}
	if y, ok := b.(bool); ok {
		x, ok := boolOf(a)
		return ok && x == y
	}
	as, aText := a.(string)
	bs, bText := b.(string)
	switch {
	case aText && bText:
		return as == bs
	case aText || bText:
		return Text(a) == Text(b)
	}
	return reflect.DeepEqual(a, b)
}

// Empty reports whether v is empty whatever its type: absent, null, "", a
// list or map with nothing in it, or a template's text for one ([], {},
// map[]).
func Empty(v any) bool {
	if s, ok := v.(string); ok {
		switch strings.TrimSpace(s) {
		case "", "<no value>", "<nil>", "null", "[]", "{}", "map[]":
			return true
		}
		return false
	}
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// Text is v as text: a string as it is, nothing as "", anything else as Go
// prints it.
func Text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		if t == "<no value>" {
			return ""
		}
		return t
	}
	return fmt.Sprint(v)
}

// Number is v as a number: any Go number, or text that reads as one.
func Number(v any) (float64, bool) {
	switch t := v.(type) {
	case int:
		return float64(t), true
	case int8:
		return float64(t), true
	case int16:
		return float64(t), true
	case int32:
		return float64(t), true
	case int64:
		return float64(t), true
	case uint:
		return float64(t), true
	case uint8:
		return float64(t), true
	case uint16:
		return float64(t), true
	case uint32:
		return float64(t), true
	case uint64:
		return float64(t), true
	case float32:
		return float64(t), true
	case float64:
		return t, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	}
	return 0, false
}

// operand is actual as a number for the number comparisons: absent is 0,
// as Kubernetes omits a zero.
func operand(actual any) (float64, bool) {
	if absent(actual) {
		return 0, true
	}
	return Number(actual)
}

func isNumber(v any) bool {
	if _, ok := v.(string); ok {
		return false
	}
	_, ok := Number(v)
	return ok
}

func boolOf(v any) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(t))
		return b, err == nil
	}
	return false, false
}

// absent reports a value that isn't there: nil, "" or a template's
// missing-key text.
func absent(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == "" || t == "<no value>"
	}
	return false
}

// members is a list value's members, nil when v is not a list.
func members(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

// NavigateRawPath returns the value at a dot-notation path in m, nil when
// any segment is missing.
func NavigateRawPath(m map[string]interface{}, path string) interface{} {
	if path == "" {
		return nil
	}
	var current interface{} = m
	for _, part := range structured.SplitField(path) {
		typed, ok := current.(map[string]interface{})
		if !ok {
			return nil
		}
		if current, ok = typed[part]; !ok {
			return nil
		}
	}
	return current
}

// NavigateDotPath returns the value at a dot-notation path in m as text, ""
// when any segment is missing.
func NavigateDotPath(m map[string]interface{}, path string) string {
	switch v := NavigateRawPath(m, path).(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		return fmt.Sprintf("%v", v)
	}
}

// clockHolds reports whether every clock field c sets holds at now: a
// condition with time and dayOfWeek is a time window on those days, not
// whichever is checked first.
func clockHolds(data map[string]interface{}, c Condition, now time.Time) bool {
	if c.Time != nil && !evalTimeWindow(c.Time, now) {
		return false
	}
	if c.DayOfWeek != nil && !DayOfWeekAt(c.DayOfWeek, now) {
		return false
	}
	if c.Cron != "" {
		if windows, ok := data[cronWindowsKey].(map[string]interface{}); ok {
			if v, ok := windows[c.Cron]; ok {
				return v == "true"
			}
		}
		return evalCronWindow(c.Cron, c.Duration.Duration, now)
	}
	return true
}
