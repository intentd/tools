package cluster

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/intentd/kel/core"
	"github.com/intentd/tools/structured"
	"gopkg.in/yaml.v3"
)

// Service is one of Services, as Compose's: its image, a reference (the
// short form) or a build that produces it, deployed when it declares
// deploy.
type Service struct {
	// Name is how other services' dependsOn refers to this one: its key in
	// Services.
	Name string `yaml:"name,omitempty"`

	// Image is the reference the service loads or deploys.
	// For a build, it is also the reference the build produces.
	// Defaults to jig-<name>-<index> or jig-image-<index> when omitted on a build.
	Image string `yaml:"image,omitempty"`

	// Build, when set, builds the image before loading it.
	Build *Build `yaml:"build,omitempty"`

	// Deploy, when set, runs the service as a Kubernetes Deployment, and a
	// ClusterIP Service when it exposes a port. Its settings (ports, env,
	// volumes, …) are written on the service itself, as Compose writes
	// them; a service runs unless it says run: false, which only builds or
	// loads its image.
	Deploy *ServiceDeploy `yaml:"-"`

	// Git is the repository the build comes from: build.context and
	// dockerfile resolve inside its checkout. Without it, they resolve
	// from the file that declares the service.
	Git *Git `yaml:"git,omitempty"`

	// DependsOn are the services this one's Deployment comes after, as Docker
	// Compose's depends_on: each started (its Deployment applied, the
	// default) or healthy (its pods ready) first. A forEach entry's base
	// name is every row.
	DependsOn structured.DependsOnMap `yaml:"dependsOn,omitempty"`

	// Networks are the networks the service is on, as Compose's: services
	// reach each other only on a network they share. The caller turns them
	// into pod labels and NetworkPolicies (see NetworkPolicy).
	Networks []string `yaml:"networks,omitempty"`

	// Labels and Annotations are the service's own, as Compose's: stamped
	// on what deploying it makes (the Deployment, its pods, the Service,
	// the env files' Secrets), the caller's labels winning over these.
	Labels      KeyValues `yaml:"labels,omitempty"`
	Annotations KeyValues `yaml:"annotations,omitempty"`

	// Include names a file whose services replace this entry, with their
	// build paths resolved from that file. It stands alone: an entry with
	// include sets nothing else. The caller expands it before using the list.
	Include string `yaml:"include,omitempty"`

	// ForEach repeats the entry once per row (Services.ExpandForEach): until
	// then its other values are templates that read .item, kept as written.
	ForEach *structured.ForEach `yaml:"forEach,omitempty"`

	// Row is where an entry ExpandForEach made came from; nil for an entry
	// written as it is.
	Row *ServiceRow `yaml:"-"`

	// Dir is the directory a forEach entry's relative paths resolve from,
	// for one that came from an include file: its rows are decoded after
	// the include, so they resolve them then.
	Dir string `yaml:"-"`

	// template is a forEach entry as written, without forEach.
	template *yaml.Node
}

// ServiceRow is where an expanded entry came from: the entry's index in its
// list, the row's index, and the entry's base name, which dependsOn uses to
// mean every row.
type ServiceRow struct {
	Entry, Index int
	Base         string
}

// Git is where a service's build comes from: a remote repository, cloned,
// or a local one, used as it is or at a branch or ref.
type Git struct {
	// URL is a remote repository (https://…, git@host:org/repo.git) or a
	// local path to one.
	URL string `yaml:"url"`
	// Branch or Ref picks what to build; neither is the default branch
	// (remote) or the working tree as it is (local).
	Branch string `yaml:"branch,omitempty"`
	Ref    string `yaml:"ref,omitempty"`
	// Pull says when a remote clone is fetched: Always (the default: every
	// run, so a branch is its latest commit) or IfNotPresent (a cached
	// clone is used as it is). A local repository is never pulled.
	Pull string `yaml:"pull,omitempty"`
}

// Pull policies for Git.Pull, in Kubernetes' words.
const (
	PullAlways       = "Always"
	PullIfNotPresent = "IfNotPresent"
)

// Build is the build block of an Image.
type Build struct {
	// Context is the build context directory.
	Context string `yaml:"context"`
	// Dockerfile is the Dockerfile path. Defaults to "Dockerfile".
	Dockerfile string `yaml:"dockerfile,omitempty"`
	// Args are the Dockerfile's ARG values, as Docker Compose's build.args:
	// --build-arg NAME=VALUE, in name order.
	Args map[string]string `yaml:"args,omitempty"`
	// Target is the stage of a multi-stage Dockerfile to build: --target.
	Target string `yaml:"target,omitempty"`
}

// ResolvePaths returns b with its paths resolved the way Docker Compose
// resolves them: Context relative to baseDir (the directory of the file that
// declares the build), and Dockerfile relative to Context. Absolute paths are
// kept as written. The Dockerfile defaults to <context>/Dockerfile.
//
// Resolve before building: `docker build -f` resolves a relative Dockerfile
// against the working directory, not the context.
func (b Build) ResolvePaths(baseDir string) Build {
	if !filepath.IsAbs(b.Context) {
		b.Context = filepath.Join(baseDir, b.Context)
	}
	b.Dockerfile = b.DockerfilePath()
	if !filepath.IsAbs(b.Dockerfile) {
		b.Dockerfile = filepath.Join(b.Context, b.Dockerfile)
	}
	return b
}

// ResolvePaths returns a copy of services with every build's paths resolved
// against baseDir; see Build.ResolvePaths. The caller's slice is not modified.
func (services Services) ResolvePaths(baseDir string) Services {
	out := make(Services, len(services))
	copy(out, services)
	for i := range out {
		if out[i].Build != nil {
			b := out[i].Build.ResolvePaths(baseDir)
			out[i].Build = &b
		}
	}
	return out
}

// DockerfilePath returns the Dockerfile to build with, defaulting to
// "Dockerfile".
func (b Build) DockerfilePath() string {
	if b.Dockerfile == "" {
		return "Dockerfile"
	}
	return b.Dockerfile
}

// UnmarshalYAML lets an Image be written as a bare string (the short form).
func (s *Service) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		// The short form runs it, as Compose does.
		*s = Service{Image: value.Value, Deploy: &ServiceDeploy{}}
		return nil
	}
	// A forEach entry is kept as written: its values are templates (a port
	// "{{ .item.port }}") that decode only once a row resolves them.
	if value.Kind == yaml.MappingNode {
		for k := 0; k+1 < len(value.Content); k += 2 {
			if value.Content[k].Value != "forEach" {
				continue
			}
			var f structured.ForEach
			raw, err := yaml.Marshal(value.Content[k+1])
			if err != nil {
				return err
			}
			if err := structured.StrictUnmarshal(raw, &f); err != nil {
				return fmt.Errorf("forEach: %w", err)
			}
			tmpl := *value
			tmpl.Content = append(append([]*yaml.Node{}, value.Content[:k]...), value.Content[k+2:]...)
			*s = Service{ForEach: &f, template: &tmpl}
			return nil
		}
	}
	return s.decode(value)
}

// serviceFields and deployFields are Service and ServiceDeploy without
// their methods, so the decoder reads them as plain fields.
type (
	serviceFields Service
	deployFields  ServiceDeploy
)

// written is a service as the file writes it: its own fields, the ones
// that run it beside them, and run.
type written struct {
	serviceFields `yaml:",inline"`
	deployFields  `yaml:",inline"`
	// Run: false only builds or loads the image; by default it runs.
	Run *bool `yaml:"run,omitempty"`
}

// decode reads a service written in full: its fields, its run settings at
// the same level, and run.
func (s *Service) decode(value *yaml.Node) error {
	for k := 0; k+1 < len(value.Content); k += 2 {
		if value.Content[k].Value == "deploy" {
			return fmt.Errorf("line %d: deploy: its settings (ports, env, volumes, …) go on the service itself now, as in Compose", value.Content[k].Line)
		}
	}
	var w written
	raw, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	if err := structured.StrictUnmarshal(raw, &w); err != nil {
		return err
	}
	*s = Service(w.serviceFields)
	if w.Run == nil || *w.Run {
		d := ServiceDeploy(w.deployFields)
		s.Deploy = &d
	} else if !reflect.DeepEqual(w.deployFields, deployFields{}) {
		return fmt.Errorf("run: false only builds or loads the image: ports, env and the other run settings don't apply")
	}
	return nil
}

// DefaultImageName is the image reference a build uses when the entry omits
// one: jig-<spec>-<index>, or jig-image-<index> when the spec has no name.
func (s *Service) DefaultImageName(specName string, index int) string {
	if specName != "" {
		return fmt.Sprintf("jig-%s-%d", specName, index)
	}
	return fmt.Sprintf("jig-image-%d", index)
}

// ResolveDefaultNames fills in default image references and deployment names.
// Image references default to jig-<spec>-<index>, or jig-image-<index>
// when the spec has no name. Deployment names default to the resolved image
// name without its registry, tag or digest.
// It returns the resolved list; the caller's slice is not modified.
func (services Services) ResolveDefaultNames(specName string) Services {
	out := make(Services, len(services))
	copy(out, services)

	for i := range out {
		svc := &out[i]

		// A service from git is named for its repository when it has no
		// name: git@github.com:acme/payments-api.git → payments-api.
		if svc.Name == "" && svc.Git != nil && svc.Git.URL != "" {
			svc.Name = core.RepoSlug(svc.Git.URL)
		}

		if svc.Build != nil && svc.Image == "" {
			svc.Image = svc.DefaultImageName(specName, i)
		}

		if svc.Deploy != nil && svc.Deploy.Name == "" {
			deploy := *svc.Deploy
			deploy.Name = or(svc.Name, svc.DefaultDeployName())
			svc.Deploy = &deploy
		}
		if svc.Name == "" {
			if svc.Deploy != nil {
				svc.Name = svc.Deploy.Name
			} else {
				svc.Name = svc.DefaultDeployName()
			}
		}
	}

	return out
}

// DefaultDeployName derives the default Kubernetes Deployment and Service
// name from an image reference by removing its registry, tag and digest.
func (s *Service) DefaultDeployName() string {
	if s.Image == "" {
		return ""
	}

	name := s.Image
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name = name[:i]
	}
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.Index(name, "@"); i >= 0 {
		name = name[:i]
	}

	return name
}

// or returns v, or def when v is empty.
func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// plural is n and noun, plural unless n is 1: "1 image", "2 images".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// DependsOn returns what svc depends on with the base name of a forEach
// entry replaced by its rows' names, each with the condition declared, so
// dependsOn: [api] is every row of api. A name a service has itself (a row's
// own, an entry's without forEach) stays as it is; an unknown one too, for
// the caller to report. services has its default names resolved.
func (services Services) DependsOn(svc Service) structured.DependsOnMap {
	out := structured.DependsOnMap{}
	for _, n := range svc.DependsOn.Names() {
		cond := svc.DependsOn[n]
		if slices.ContainsFunc(services, func(other Service) bool { return other.Name == n }) {
			out[n] = cond
			continue
		}
		rows := 0
		for _, other := range services {
			if other.Row != nil && other.Row.Base == n {
				out[other.Name] = cond
				rows++
			}
		}
		if rows == 0 {
			out[n] = cond
		}
	}
	return out
}
