package cluster

import (
	"fmt"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/intentd/tools/schemagen"
	"github.com/intentd/tools/structured"
	"github.com/invopop/jsonschema"
)

// VolumeType is what a volume mount mounts, as Docker Compose names it.
type VolumeType string

const (
	// VolumeTypeVolume is a named volume (a PersistentVolumeClaim), or an
	// anonymous one (an emptyDir, the pod's lifetime) without a source.
	VolumeTypeVolume VolumeType = "volume"
	// VolumeTypeBind is a folder of the host.
	VolumeTypeBind VolumeType = "bind"
	// VolumeTypeTmpfs is memory (an emptyDir in memory).
	VolumeTypeTmpfs VolumeType = "tmpfs"
)

// Volume is one mount of a container, as Docker Compose writes it:
//
//	volumes:
//	  - data:/var/lib/data         # named: declared in environment.volumes
//	  - ./src:/app/src:ro          # bind: a folder of the host, read-only
//	  - /tmp                       # anonymous: the pod's lifetime
//	  - { type: tmpfs, target: /cache }
type Volume struct {
	// Type is volume (the default), bind or tmpfs.
	Type VolumeType `yaml:"type,omitempty"`
	// Source is the named volume, or the host folder of a bind; empty for
	// an anonymous volume and tmpfs.
	Source string `yaml:"source,omitempty"`
	// Target is where it is mounted in the container.
	Target string `yaml:"target"`
	// ReadOnly mounts it read-only.
	ReadOnly bool `yaml:"readOnly,omitempty"`
}

// Volumes are a container's mounts.
type Volumes []Volume

// UnmarshalYAML reads Compose's short form, source:target[:ro|:rw] or a
// target alone, as well as the struct, strictly. A source that is a path
// (./, ../, /, ~) is a bind; another is a named volume.
func (v *Volume) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		parts := strings.Split(value.Value, ":")
		switch len(parts) {
		case 1:
			*v = Volume{Type: VolumeTypeVolume, Target: parts[0]}
			return nil
		case 2, 3:
			*v = Volume{Type: VolumeTypeVolume, Source: parts[0], Target: parts[1]}
			if isHostPath(parts[0]) {
				v.Type = VolumeTypeBind
			}
			if len(parts) == 3 {
				switch parts[2] {
				case "ro":
					v.ReadOnly = true
				case "rw":
				default:
					return fmt.Errorf("volume %q: mode %q: ro or rw", value.Value, parts[2])
				}
			}
			return nil
		}
		return fmt.Errorf("volume %q: source:target[:ro|:rw], or a target", value.Value)
	}
	raw, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	type plain Volume
	if err := structured.StrictUnmarshal(raw, (*plain)(v)); err != nil {
		return err
	}
	if v.Type == "" {
		v.Type = VolumeTypeVolume
		if isHostPath(v.Source) {
			v.Type = VolumeTypeBind
		}
	}
	return nil
}

// JSONSchemaExtend accepts Compose's short form beside the struct, as
// UnmarshalYAML does.
func (Volume) JSONSchemaExtend(s *jsonschema.Schema) {
	schemagen.Accept(s, schemagen.Str("source:target[:ro|:rw], or a target: data:/var/lib/data, ./src:/app, /tmp"))
}

// isHostPath reports whether a source names a host folder, not a volume.
func isHostPath(source string) bool {
	return strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~")
}

// Named reports whether v is a named volume: a claim that outlives pods.
func (v Volume) Named() bool { return v.Type == VolumeTypeVolume && v.Source != "" }

// Validate reports a mount without an absolute target, a type that isn't
// one, a bind without a source, a tmpfs with one.
func (v Volume) Validate() error {
	switch {
	case !path.IsAbs(v.Target):
		return fmt.Errorf("target %q: an absolute path in the container", v.Target)
	case v.Type != VolumeTypeVolume && v.Type != VolumeTypeBind && v.Type != VolumeTypeTmpfs:
		return fmt.Errorf("type %q: volume, bind or tmpfs", v.Type)
	case v.Type == VolumeTypeBind && v.Source == "":
		return fmt.Errorf("target %s: a bind needs a source folder", v.Target)
	case v.Type == VolumeTypeTmpfs && v.Source != "":
		return fmt.Errorf("target %s: a tmpfs has no source", v.Target)
	}
	return nil
}

// mounts are the pod's volumes and the container's mounts for vs: a named
// volume is the claim named as it is, an anonymous one and a tmpfs an
// emptyDir (in memory for a tmpfs), a bind the node's folder (hostPath).
func (vs Volumes) mounts() ([]corev1.Volume, []corev1.VolumeMount) {
	var volumes []corev1.Volume
	var mounts []corev1.VolumeMount
	for i, v := range vs {
		name := fmt.Sprintf("volume-%d", i)
		src := corev1.VolumeSource{}
		switch {
		case v.Named():
			src.PersistentVolumeClaim = &corev1.PersistentVolumeClaimVolumeSource{ClaimName: v.Source, ReadOnly: v.ReadOnly}
		case v.Type == VolumeTypeBind:
			t := corev1.HostPathDirectoryOrCreate
			src.HostPath = &corev1.HostPathVolumeSource{Path: v.Source, Type: &t}
		case v.Type == VolumeTypeTmpfs:
			src.EmptyDir = &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory}
		default:
			src.EmptyDir = &corev1.EmptyDirVolumeSource{}
		}
		volumes = append(volumes, corev1.Volume{Name: name, VolumeSource: src})
		mounts = append(mounts, corev1.VolumeMount{Name: name, MountPath: v.Target, ReadOnly: v.ReadOnly})
	}
	return volumes, mounts
}

// hasNamed reports whether a named volume is mounted: the Deployment is
// then recreated, not rolled (a ReadWriteOnce claim isn't attached to a new
// pod while the old one holds it).
func (vs Volumes) hasNamed() bool {
	for _, v := range vs {
		if v.Named() {
			return true
		}
	}
	return false
}

// DefaultVolumeSize is a named volume's size when none is declared.
const DefaultVolumeSize = "1Gi"

// VolumeClaim is the claim of a named volume in namespace: ReadWriteOnce,
// size (DefaultVolumeSize when empty), storageClass the cluster's default
// when empty, with labels.
func VolumeClaim(name, namespace, size, storageClass string, labels map[string]string) (*corev1.PersistentVolumeClaim, error) {
	if size == "" {
		size = DefaultVolumeSize
	}
	q, err := resource.ParseQuantity(size)
	if err != nil {
		return nil, fmt.Errorf("volume %s: size %q: %w", name, size, err)
	}
	pvc := &corev1.PersistentVolumeClaim{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: labels},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: q}},
		},
	}
	if storageClass != "" {
		pvc.Spec.StorageClassName = &storageClass
	}
	return pvc, nil
}
