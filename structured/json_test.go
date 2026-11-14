package structured

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestJSONNormalize(t *testing.T) {
	cases := []struct {
		name string
		in   interface{}
		want interface{}
	}{
		// ── numeric types collapse to float64 ────────────────────────────
		{"int", 42, float64(42)},
		{"int64", int64(42), float64(42)},
		{"int32", int32(42), float64(42)},
		{"uint", uint(42), float64(42)},
		{"float32", float32(1.5), float64(1.5)},
		{"float64", 1.5, float64(1.5)},
		{"negative int", -7, float64(-7)},
		{"zero", 0, float64(0)},

		// ── non-numeric scalars pass through ─────────────────────────────
		{"string", "hello", "hello"},
		{"bool true", true, true},
		{"bool false", false, false},
		{"nil", nil, nil},

		// ── containers ───────────────────────────────────────────────────
		{
			name: "map with int values",
			in:   map[string]interface{}{"replicas": 3, "port": 8080},
			want: map[string]interface{}{"replicas": float64(3), "port": float64(8080)},
		},
		{
			name: "nested map",
			in:   map[string]interface{}{"scaling": map[string]interface{}{"min": 2}},
			want: map[string]interface{}{"scaling": map[string]interface{}{"min": float64(2)}},
		},
		{
			name: "slice of ints",
			in:   []interface{}{1, 2, 3},
			want: []interface{}{float64(1), float64(2), float64(3)},
		},
		{
			name: "empty map",
			in:   map[string]interface{}{},
			want: map[string]interface{}{},
		},
		{
			name: "empty slice",
			in:   []interface{}{},
			want: []interface{}{},
		},

		// ── the comparison this function exists for ──────────────────────
		{
			name: "int64 from API server matches float64 from JSON",
			in:   int64(5),
			want: float64(5),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := JSONNormalize(tc.in)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestJSONNormalize_EqualAfterNormalize is the property the migrator relies
// on: values that came from different sources compare equal after
// normalization even when their Go types differ.
func TestJSONNormalize_EqualAfterNormalize(t *testing.T) {
	fromAPI := map[string]interface{}{
		"replicas": int64(3),
		"image":    "nginx:1.25",
	}
	fromAnnotation := map[string]interface{}{
		"replicas": float64(3),
		"image":    "nginx:1.25",
	}

	// Without normalization, the types differ.
	assert.NotEqual(t, fromAPI, fromAnnotation)

	// With normalization, they match.
	assert.Equal(t,
		JSONNormalize(fromAPI),
		JSONNormalize(fromAnnotation),
	)
}

// TestJSONNormalize_UnmarshalableInputReturnsOriginal documents the fallback:
// when the value cannot be marshalled (channels, funcs, cycles), the original
// is returned unchanged rather than nil or a partial value.
func TestJSONNormalize_UnmarshalableInputReturnsOriginal(t *testing.T) {
	ch := make(chan int)
	got := JSONNormalize(ch)

	// Channels can't marshal, so the original value comes back.
	assert.Equal(t, ch, got)
}

func BenchmarkJSONNormalize(b *testing.B) {
	v := map[string]interface{}{"replicas": int64(3), "image": "nginx:1.25"}

	for b.Loop() {
		JSONNormalize(v)
	}
}

func TestLookupPath(t *testing.T) {
	doc := map[string]any{
		"totals": map[string]any{
			"migrated": float64(1),
			"drifted":  float64(1),
		},
		"kinds": []any{
			map[string]any{
				"crs": []any{
					map[string]any{"fields": []any{"logLevel"}},
				},
			},
		},
		"metadata": map[string]any{
			"annotations": map[string]any{
				"inrun.dev/migrate-field-snapshot": `{"replicas":4}`,
			},
		},
		"nullField":              nil,
		"app.kubernetes.io/name": "escaped",
	}

	cases := []struct {
		name   string
		path   string
		want   any
		wantOK bool
	}{
		{"scalar", ".totals.migrated", float64(1), true},
		{"no leading dot", "totals.drifted", float64(1), true},
		{"nested array index", ".kinds[0].crs[0].fields", []any{"logLevel"}, true},
		{"array whole", ".kinds[0].crs", []any{map[string]any{"fields": []any{"logLevel"}}}, true},
		{"escaped dot key", `.metadata.annotations.inrun\.dev/migrate-field-snapshot`, `{"replicas":4}`, true},
		{"resolved null", ".nullField", nil, true},
		{"missing key", ".totals.nope", nil, false},
		{"index out of range", ".kinds[5].crs", nil, false},
		{"index on non-array", ".totals[0]", nil, false},
		{"index into array", ".kinds[0].crs[0].fields[0]", "logLevel", true},
		{"key on non-map", ".kinds[0].crs[0].fields[0].x", nil, false},
		{"empty path", "", doc, true},
		{"bad index syntax", ".kinds[abc]", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := LookupPath(doc, tc.path)
			if ok != tc.wantOK {
				t.Fatalf("LookupPath(%q) ok=%v, want %v", tc.path, ok, tc.wantOK)
			}
			if ok && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("LookupPath(%q) = %#v, want %#v", tc.path, got, tc.want)
			}
		})
	}
}

func TestLookupPathEmptyPathReturnsDocument(t *testing.T) {
	doc := map[string]any{"a": float64(1)}
	got, ok := LookupPath(doc, "")
	if !ok || !reflect.DeepEqual(got, doc) {
		t.Fatalf("empty path = (%#v, %v), want document", got, ok)
	}
}

func TestLookupPathBadIndex(t *testing.T) {
	doc := map[string]any{"a": []any{float64(1)}}
	if _, ok := LookupPath(doc, ".a[abc]"); ok {
		t.Fatal("malformed index: want ok=false")
	}
	if _, ok := LookupPath(doc, ".a[0"); ok {
		t.Fatal("unclosed index: want ok=false")
	}
}

// JSON text is decoded, numbers staying numbers; anything else comes back
// as the text, trimmed.
func TestParseJSON(t *testing.T) {
	assert.Equal(t, map[string]any{"a": float64(1)}, ParseJSON(` {"a": 1} `))
	assert.Equal(t, float64(3), ParseJSON("3"))
	assert.Equal(t, []any{"x"}, ParseJSON(`["x"]`))
	assert.Equal(t, "plain text", ParseJSON("  plain text\n"))
	assert.Equal(t, "", ParseJSON("   "))
}

// Whole numbers become integers, at any depth; fractions and other values
// stay as they are, and the input is not changed.
func TestWholeNumbers(t *testing.T) {
	in := map[string]any{"replicas": float64(2), "ratio": 0.5, "list": []any{float64(3), "x"}}
	assert.Equal(t, map[string]any{"replicas": int64(2), "ratio": 0.5, "list": []any{int64(3), "x"}}, WholeNumbers(in))
	assert.Equal(t, float64(2), in["replicas"], "the input is left as it was")
	assert.Equal(t, int64(-4), WholeNumbers(float64(-4)))
	assert.Equal(t, "2", WholeNumbers("2"))
}
