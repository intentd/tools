package kube

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
)

// CheckObjectPath reports an error when path starts at a field of gvk's
// objects (metadata, spec, a ConfigMap's data, …) and names a field those
// objects don't have. A kind client-go knows (a built-in) is checked against
// its Go type; any other kind's metadata the same way, and its spec against
// crdFile's schema when crdFile is set. Anything else is not checked: a path
// rooted elsewhere, a custom kind's spec without a crdFile, a map's keys, and
// values with a shape of their own (a quantity, a raw extension).
func CheckObjectPath(gvk schema.GroupVersionKind, crdFile, path string) error {
	segs := pathSegments(path)
	if len(segs) == 0 {
		return nil
	}
	if obj, err := clientgoscheme.Scheme.New(gvk); err == nil {
		t := reflect.TypeOf(obj)
		if _, ok := field(t, segs[0]); !ok {
			return nil
		}
		return walkType(t, segs, path)
	}
	switch segs[0] {
	case "metadata":
		return walkType(reflect.TypeOf(metav1.ObjectMeta{}), segs[1:], path)
	case "spec":
		if crdFile == "" || len(segs) == 1 {
			return nil
		}
		s, err := ReadSchemaFromCRDFile(crdFile)
		if err != nil || s == nil {
			return nil
		}
		return walkSchema(s, segs[1:], path)
	}
	return nil
}

// pathSegments splits a dot path, dropping a leading dot and list indices:
// spec.containers[0].image is spec, containers, image.
func pathSegments(path string) []string {
	path = strings.TrimPrefix(strings.TrimSpace(path), ".")
	if path == "" {
		return nil
	}
	segs := strings.Split(path, ".")
	for i, s := range segs {
		if j := strings.IndexByte(s, '['); j >= 0 {
			segs[i] = s[:j]
		}
	}
	return segs
}

var marshaler = reflect.TypeOf((*json.Marshaler)(nil)).Elem()

// walkType follows segs through Go type t by JSON field names.
func walkType(t reflect.Type, segs []string, path string) error {
	for _, seg := range segs {
		t = elem(t)
		if t.Implements(marshaler) || reflect.PointerTo(t).Implements(marshaler) {
			return nil
		}
		switch t.Kind() {
		case reflect.Map, reflect.Interface:
			return nil
		case reflect.Struct:
			next, ok := field(t, seg)
			if !ok {
				return fmt.Errorf("path %q: %s has no field %q (it has: %s)", path, t.Name(), seg, strings.Join(fieldNames(t), ", "))
			}
			t = next
		default:
			return fmt.Errorf("path %q: %q is under a %s, which has no fields", path, seg, t.Kind())
		}
	}
	return nil
}

// elem looks through pointers, slices and arrays: a path names a list's
// fields directly or through an index.
func elem(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = t.Elem()
	}
	return t
}

// field finds the field struct t serializes as name, inline fields included.
func field(t reflect.Type, name string) (reflect.Type, bool) {
	t = elem(t)
	if t.Kind() != reflect.Struct {
		return nil, false
	}
	for i := range t.NumField() {
		f := t.Field(i)
		tag, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && (tag == "" || strings.Contains(opts, "inline")) {
			if ft, ok := field(f.Type, name); ok {
				return ft, true
			}
			continue
		}
		if tag == name {
			return f.Type, true
		}
	}
	return nil, false
}

func fieldNames(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		tag, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case f.Anonymous && (tag == "" || strings.Contains(opts, "inline")):
			out = append(out, fieldNames(elem(f.Type))...)
		case tag != "" && tag != "-":
			out = append(out, tag)
		}
	}
	slices.Sort(out)
	return out
}

// walkSchema follows segs through a CRD's OpenAPI schema.
func walkSchema(s *apiextensions.JSONSchemaProps, segs []string, path string) error {
	for _, seg := range segs {
		for s.Items != nil && s.Items.Schema != nil {
			s = s.Items.Schema
		}
		if s.XPreserveUnknownFields != nil && *s.XPreserveUnknownFields {
			return nil
		}
		if s.AdditionalProperties != nil || len(s.Properties) == 0 {
			return nil
		}
		next, ok := s.Properties[seg]
		if !ok {
			names := make([]string, 0, len(s.Properties))
			for n := range s.Properties {
				names = append(names, n)
			}
			slices.Sort(names)
			return fmt.Errorf("path %q: the schema has no field %q here (it has: %s)", path, seg, strings.Join(names, ", "))
		}
		s = &next
	}
	return nil
}
