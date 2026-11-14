package cluster

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

// Compose's short forms and the struct: a path source is a bind, another
// a named volume, a target alone anonymous; :ro reads only.
func TestVolumeUnmarshal(t *testing.T) {
	var d struct {
		Volumes Volumes `yaml:"volumes"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(`volumes:
  - data:/var/lib/data
  - ./src:/app/src:ro
  - /tmp
  - { type: tmpfs, target: /cache }
  - { source: ../shared, target: /shared }
`), &d))
	assert.Equal(t, Volumes{
		{Type: VolumeTypeVolume, Source: "data", Target: "/var/lib/data"},
		{Type: VolumeTypeBind, Source: "./src", Target: "/app/src", ReadOnly: true},
		{Type: VolumeTypeVolume, Target: "/tmp"},
		{Type: VolumeTypeTmpfs, Target: "/cache"},
		{Type: VolumeTypeBind, Source: "../shared", Target: "/shared"},
	}, d.Volumes)

	assert.Error(t, yaml.Unmarshal([]byte("volumes: [data:/x:rx]"), &d), "a mode is ro or rw")
	assert.Error(t, yaml.Unmarshal([]byte("volumes: [{target: /x, readonly: true}]"), &d), "strict: readOnly")
}

func TestVolumeValidate(t *testing.T) {
	assert.NoError(t, Volume{Type: VolumeTypeVolume, Source: "data", Target: "/data"}.Validate())
	assert.ErrorContains(t, Volume{Type: VolumeTypeVolume, Target: "data"}.Validate(), "absolute")
	assert.ErrorContains(t, Volume{Type: VolumeTypeBind, Target: "/x"}.Validate(), "needs a source")
	assert.ErrorContains(t, Volume{Type: VolumeTypeTmpfs, Source: "x", Target: "/x"}.Validate(), "no source")
	assert.ErrorContains(t, Volume{Type: "nfs", Target: "/x"}.Validate(), "volume, bind or tmpfs")
}

// A named volume is its claim, and the Deployment is recreated, not rolled;
// an anonymous one an emptyDir, a tmpfs one in memory.
func TestDeploymentSpec_Volumes(t *testing.T) {
	d := &ServiceDeploy{Volumes: Volumes{
		{Type: VolumeTypeVolume, Source: "data", Target: "/var/lib/data"},
		{Type: VolumeTypeVolume, Target: "/tmp"},
		{Type: VolumeTypeTmpfs, Target: "/cache", ReadOnly: true},
	}}
	dep := d.DeploymentSpec("api:dev")
	pod := dep.Spec.Template.Spec
	require.Len(t, pod.Volumes, 3)
	assert.Equal(t, "data", pod.Volumes[0].PersistentVolumeClaim.ClaimName)
	assert.NotNil(t, pod.Volumes[1].EmptyDir)
	assert.Equal(t, corev1.StorageMediumMemory, pod.Volumes[2].EmptyDir.Medium)
	mounts := pod.Containers[0].VolumeMounts
	assert.Equal(t, "/var/lib/data", mounts[0].MountPath)
	assert.True(t, mounts[2].ReadOnly)
	assert.Equal(t, appsv1.RecreateDeploymentStrategyType, dep.Spec.Strategy.Type)

	plain := (&ServiceDeploy{}).DeploymentSpec("api:dev")
	assert.Empty(t, plain.Spec.Strategy.Type, "no named volume: the default rollout")
}

func TestVolumeClaim(t *testing.T) {
	pvc, err := VolumeClaim("data", "shop", "", "", nil)
	require.NoError(t, err)
	assert.Equal(t, "1Gi", pvc.Spec.Resources.Requests.Storage().String())
	assert.Nil(t, pvc.Spec.StorageClassName, "the cluster's default class")

	pvc, err = VolumeClaim("data", "shop", "5Gi", "fast", map[string]string{"a": "b"})
	require.NoError(t, err)
	assert.Equal(t, "5Gi", pvc.Spec.Resources.Requests.Storage().String())
	assert.Equal(t, "fast", *pvc.Spec.StorageClassName)
	assert.Equal(t, "b", pvc.Labels["a"])

	_, err = VolumeClaim("data", "shop", "lots", "", nil)
	assert.Error(t, err)
}

// The caller's labels are on what deploying makes, beside the image's own;
// the selector stays the image's alone (it can't change).
func TestDeploy_Labels(t *testing.T) {
	d := &ServiceDeploy{Ports: Ports{{Port: 80, Host: 80}}, Labels: map[string]string{"app.kubernetes.io/managed-by": "jig"}}
	dep := d.DeploymentSpec("api:dev")
	assert.Equal(t, "jig", dep.Labels["app.kubernetes.io/managed-by"])
	assert.Equal(t, "jig", dep.Spec.Template.Labels["app.kubernetes.io/managed-by"])
	assert.Equal(t, map[string]string{"app.kubernetes.io/name": "api"}, dep.Spec.Selector.MatchLabels)
	assert.Equal(t, "jig", d.ServiceSpec("api:dev").Labels["app.kubernetes.io/managed-by"])
}
