package condition_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/intentd/tools/condition"
)

// Comparison values are written as YAML writes them: numbers, bools and
// text, and lists as lists.
func TestTypedValues(t *testing.T) {
	var c condition.Condition
	require.NoError(t, yaml.Unmarshal([]byte(`
field: spec.replicas
max: 10
equals: true
in: [kube-system, kube-public]
between: [1, 10]
`), &c))
	assert.Equal(t, 10, c.Max)
	assert.Equal(t, true, c.Equals)
	assert.Equal(t, []any{"kube-system", "kube-public"}, c.In)
	assert.Equal(t, []any{1, 10}, c.Between)

	data := map[string]any{"spec": map[string]any{"replicas": 12, "enabled": true, "env": "prod"}}
	var conds condition.Conditions
	require.NoError(t, yaml.Unmarshal([]byte(`
- field: spec.replicas
  min: 10
- field: spec.replicas
  between: [10, 20]
- field: spec.enabled
  equals: true
- field: spec.env
  in: [dev, prod]
`), &conds))
	assert.True(t, evalConds(data, conds))
	require.NoError(t, yaml.Unmarshal([]byte("- field: spec.replicas\n  max: 10\n"), &conds))
	assert.False(t, evalConds(data, conds))
}

// A list or map where one value belongs, or a range that isn't two numbers,
// is refused.
func TestTypedValuesChecked(t *testing.T) {
	for _, doc := range []string{"field: x\nmax: [1, 2]\n", "field: x\nequals: {a: b}\n", "field: x\nbetween: [1]\n"} {
		var c condition.Condition
		require.NoError(t, yaml.Unmarshal([]byte(doc), &c))
		assert.Error(t, c.Check(), doc)
	}
}

// empty knows what empty means for every type, at a path and as an
// expression's text; empty: false is notEmpty: true.
func TestEmpty(t *testing.T) {
	data := map[string]any{
		"list": []any{}, "full": []any{"a"},
		"map": map[string]any{}, "text": "", "word": "x", "null": nil, "zero": 0,
	}
	yes, no := true, false
	for field, want := range map[string]bool{
		"list": true, "full": false, "map": true, "text": true, "word": false,
		"null": true, "missing": true, "zero": false,
	} {
		assert.Equal(t, want, evalConds(data, condition.Conditions{{Field: field, Compare: condition.Compare{Empty: &yes}}}), "empty %s", field)
		assert.Equal(t, !want, evalConds(data, condition.Conditions{{Field: field, Compare: condition.Compare{NotEmpty: &yes}}}), "notEmpty %s", field)
		assert.Equal(t, !want, evalConds(data, condition.Conditions{{Field: field, Compare: condition.Compare{Empty: &no}}}), "empty: false %s", field)
	}
	for text, want := range map[string]bool{"[]": true, "{}": true, "map[]": true, "": true, "[a]": false, "0": false} {
		assert.Equal(t, want, condition.Apply(condition.OpEmpty, text, "", nil, "{{ x }}"), "expression text %q", text)
	}
}
