package condition_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/tools/condition"
)

func TestComparisons_NoneMeansExists(t *testing.T) {
	cmp, _ := condition.Condition{Field: "spec.x"}.Resolve()
	assert.Equal(t, condition.OpExists, cmp.Op)
}

func TestComparisons_MoreThanOneRejected(t *testing.T) {
	c := condition.Condition{Field: "spec.x", Compare: condition.Compare{Min: 1, Max: 3}}
	assert.Equal(t, []string{"min", "max"}, c.DeclaredNames())
	err := c.Check()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "declares min and max")
}

func TestComparisons_TypeOfMustBeAType(t *testing.T) {
	assert.NoError(t, condition.Condition{Field: "spec.x", Compare: condition.Compare{TypeOf: "slice"}}.Check())
	err := condition.Condition{Field: "spec.x", Compare: condition.Compare{TypeOf: "list"}}.Check()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "map, slice, string, number, bool, null")
}

func TestComparisonNames_FlagsThenValues(t *testing.T) {
	names := condition.ComparisonNames()
	assert.Equal(t, "exists", names[0])
	assert.Contains(t, names, "typeOf")
	assert.NotContains(t, names, "greaterThanOrEqual")
}

func TestResolve_FirstDeclaredWins(t *testing.T) {
	yes := true
	cmp, v := condition.Compare{Unique: &yes, Equals: "a"}.Resolve()
	assert.Equal(t, "unique", cmp.Name)
	assert.Equal(t, condition.OpUnique, cmp.Op)
	assert.Nil(t, v)
}

func TestApply_Typed(t *testing.T) {
	data := map[string]interface{}{"n": 5.0}
	assert.True(t, condition.Apply(condition.OpGte, 5.0, 5, data, "n"))
	assert.True(t, condition.Apply(condition.OpGte, "5", 5, data, "n"), "a template's text reads as the number")
	assert.False(t, condition.Apply(condition.OpGt, 5, "x", data, "n"))
	assert.True(t, condition.Apply(condition.OpNotBetween, 11, []any{1, 10}, data, "n"))
	assert.True(t, condition.Apply(condition.OpTypeOf, 5.0, "number", data, "n"))
	assert.True(t, condition.Apply(condition.OpIn, nil, []any{"", "Pending"}, data, "missing"))
	assert.True(t, condition.Apply(condition.OpEquals, true, "true", data, "b"))
	assert.True(t, condition.Apply(condition.OpEquals, 10, 10.0, data, "n"))
	assert.False(t, condition.Apply(condition.OpEquals, "10", "010", data, "n"), "text compares as text")
	assert.True(t, condition.Apply(condition.OpEquals, []any{"a"}, []any{"a"}, data, "l"))
}
