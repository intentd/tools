package cluster

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

// Nested values, lists and strings reach the chart as written: the file
// reads back as the same map.
func TestValuesFile(t *testing.T) {
	values := map[string]interface{}{
		"image":      map[string]interface{}{"repository": "ghcr.io/intentd/once", "tag": "0.1.0-rc.3"},
		"namespaces": []interface{}{"shop", "blog"},
		"replicas":   2,
		"greeting":   "true",
	}
	path, err := valuesFile(values)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]interface{}
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	image := got["image"].(map[string]interface{})
	if image["tag"] != "0.1.0-rc.3" || image["repository"] != "ghcr.io/intentd/once" {
		t.Errorf("image = %v", image)
	}
	if got["greeting"] != "true" {
		t.Errorf("greeting = %#v: a string stays a string", got["greeting"])
	}
	if len(got["namespaces"].([]interface{})) != 2 || got["replicas"] != 2 {
		t.Errorf("got %v", got)
	}
}
