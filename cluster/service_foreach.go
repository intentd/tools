package cluster

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	kelcore "github.com/intentd/kel/core"
	"github.com/intentd/tools/resolver"
	"github.com/intentd/tools/structured"
)

// ExpandForEach repeats each entry with forEach once per row, in place, and
// returns the list the rest of a run sees: every entry concrete, none with
// forEach. Per row, the entry's templates are resolved with r and the row
// (.item, .index, .<as>), then decoded as a service, so a templated number
// (port: "{{ .item.port }}") becomes one. ${{ env.… }} and the other
// contexts are left for the run to expand. A template that reads anything
// but the row fails: when services expand, only the row is there.
//
// A row's name: a templated name, resolved and slugified; else
// <base>-<entry>-<row>, where the base is the entry's name, the repository's
// for one from git (KEL's RepoSlug), or the image's.
func (services Services) ExpandForEach(r *resolver.Resolver) (Services, error) {
	return structured.ExpandForEach(services,
		func(svc Service) (bool, []any, error) {
			if svc.ForEach == nil {
				return false, nil, nil
			}
			rows, err := svc.ForEach.Rows()
			return true, rows, err
		},
		func(src Service, entry int, item any, row int) (Service, error) {
			at := fmt.Sprintf("services.%s forEach row %d", rowBase(field(src.template, "name"), src), row)
			node := copyNode(src.template)
			if err := resolveNode(r.WithItem(item, src.ForEach.As, row), node); err != nil {
				return Service{}, fmt.Errorf("%s: %w", at, err)
			}
			raw, err := yaml.Marshal(node)
			if err != nil {
				return Service{}, fmt.Errorf("%s: %w", at, err)
			}
			var svc Service
			if err := structured.StrictUnmarshal(raw, &svc); err != nil {
				return Service{}, fmt.Errorf("%s: %w", at, err)
			}
			if svc.ForEach != nil {
				return Service{}, fmt.Errorf("%s: forEach inside a row: one forEach per entry", at)
			}
			name := field(src.template, "name")
			base := rowBase(name, svc)
			if structured.IsTemplate(name) {
				svc.Name = kelcore.Slugify(svc.Name)
			} else {
				svc.Name = fmt.Sprintf("%s-%d-%d", base, entry, row)
			}
			svc.Row = &ServiceRow{Entry: entry, Index: row, Base: base}
			svc.Dir = src.Dir
			return svc, nil
		})
}

// rowBase is the name an entry's rows share, which dependsOn reads as every row:
// a name's text before its first template (slugified), else the
// repository's for an image from git, else the image's.
func rowBase(name string, svc Service) string {
	if i := strings.Index(name, "{{"); i >= 0 {
		name = name[:i]
	}
	if base := kelcore.Slugify(name); base != "" {
		return base
	}
	if svc.Git != nil && svc.Git.URL != "" {
		return kelcore.RepoSlug(svc.Git.URL)
	}
	if base := svc.DefaultDeployName(); base != "" {
		return kelcore.Slugify(base)
	}
	return "image"
}

// resolveNode resolves every template in node's scalars with r, in place. A
// scalar it changes loses its tag and quoting, so it decodes as its new
// value does: "8080" into a port.
func resolveNode(r *resolver.Resolver, node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		if !structured.IsTemplate(node.Value) && !structured.IsCEL(node.Value) {
			return nil
		}
		const hint = "when images expand there is .item, .index and .<as>; use ${{ env.… }} or ${{ ecosystem.… }} for the run's values"
		out, missing, err := r.ResolveStrict(node.Value)
		switch {
		case err != nil:
			return fmt.Errorf("%q: %w (if it reads a value a row doesn't have: %s)", node.Value, err, hint)
		case missing:
			return fmt.Errorf("%q reads a value a row doesn't have: %s", node.Value, hint)
		}
		node.Value, node.Tag, node.Style = out, "", 0
		return nil
	}
	for _, c := range node.Content {
		if err := resolveNode(r, c); err != nil {
			return err
		}
	}
	return nil
}

// copyNode is a deep copy of n.
func copyNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		c.Content[i] = copyNode(child)
	}
	return &c
}

// field is the scalar value of key in a mapping node, as written.
func field(n *yaml.Node, key string) string {
	if n == nil || n.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key && n.Content[i+1].Kind == yaml.ScalarNode {
			return n.Content[i+1].Value
		}
	}
	return ""
}
