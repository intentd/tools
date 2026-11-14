package assert

import (
	"context"
	"testing"

	"gopkg.in/yaml.v3"
)

// countLines counts the matching lines, CRLF or LF; an empty output is 0.
func TestApplyExtract_CountLines(t *testing.T) {
	logs := "once: running migrate v1\nmigrating the shop database\r\nonce: migrate v1 is running on a: waiting\nonce: migrate v1 is done already\n"
	for _, tc := range []struct {
		patterns Patterns
		output   string
		want     string
	}{
		{Patterns{"migrating the shop database"}, logs, "1"},
		{Patterns{": waiting", "is done already"}, logs, "2"},
		{Patterns{": waiting$|is done already$"}, logs, "2"},
		{Patterns{"nothing"}, logs, "0"},
		{Patterns{"."}, "", "0"},
	} {
		got, err := ApplyExtract(context.Background(), ExtractRequest{Output: tc.output, Extractor: Extractor{CountLines: tc.patterns}})
		if err != nil || got != tc.want {
			t.Errorf("countLines %q = %q, %v; want %q", tc.patterns, got, err, tc.want)
		}
	}
}

// Only one extractor picks the value, and the pattern must compile.
func TestExtractor_Validate(t *testing.T) {
	if err := (Extractor{CountLines: Patterns{"^ok$"}}).Validate(); err != nil {
		t.Errorf("a valid pattern: %v", err)
	}
	if err := (Extractor{CountLines: Patterns{"ok", "("}}).Validate(); err == nil {
		t.Error("a bad pattern passed")
	}
	if err := (Extractor{JQ: ".a", CountLines: Patterns{"x"}}).Validate(); err == nil {
		t.Error("two extractors passed")
	}
}

// countLines reads one pattern alone, or a list.
func TestPatterns_UnmarshalYAML(t *testing.T) {
	var one, many struct {
		C Patterns `yaml:"countLines"`
	}
	if err := yaml.Unmarshal([]byte("countLines: is done"), &one); err != nil || len(one.C) != 1 || one.C[0] != "is done" {
		t.Errorf("one: %v %v", one.C, err)
	}
	if err := yaml.Unmarshal([]byte("countLines:\n  - a\n  - b"), &many); err != nil || len(many.C) != 2 {
		t.Errorf("a list: %v %v", many.C, err)
	}
}
