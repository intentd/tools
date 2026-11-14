package cluster

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
	corev1 "k8s.io/api/core/v1"

	"github.com/intentd/tools/structured/structuredtest"
)

// deploy.env lands in the container in name order, the same Deployment
// every run; envFrom loads each Secret whole.
func TestDeploymentSpec_EnvAndEnvFrom(t *testing.T) {
	d := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 8090, Host: 8090}},
		Env:     map[string]string{"B_URL": "b", "A_URL": "a"},
		EnvFrom: []string{"shop-deps"},
	}
	c := d.DeploymentSpec("api:dev").Spec.Template.Spec.Containers[0]
	assert.Equal(t, []corev1.EnvVar{{Name: "A_URL", Value: "a"}, {Name: "B_URL", Value: "b"}}, c.Env)
	if assert.Len(t, c.EnvFrom, 1) {
		assert.Equal(t, "shop-deps", c.EnvFrom[0].SecretRef.Name)
	}
	plain := (&ServiceDeploy{Name: "w", Ports: Ports{{Port: 80, Host: 80}}}).DeploymentSpec("w:dev").Spec.Template.Spec.Containers[0]
	assert.Nil(t, plain.Env)
	assert.Nil(t, plain.EnvFrom)
}

// The app container is named for the Deployment unless containerName says
// otherwise; the Deployment keeps its name.
func TestDeploymentSpec_ContainerName(t *testing.T) {
	d := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 80, Host: 80}}}
	assert.Equal(t, "api", d.DeploymentSpec("api:dev").Spec.Template.Spec.Containers[0].Name)
	d.ContainerName = "app"
	dep := d.DeploymentSpec("api:dev")
	assert.Equal(t, "app", dep.Spec.Template.Spec.Containers[0].Name)
	assert.Equal(t, "api", dep.Name)
}

// The service's labels and annotations are on the Deployment, its pods
// and the Service; the pod's own name label stays.
func TestDeploymentSpec_LabelsAndAnnotations(t *testing.T) {
	d := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 80, Host: 80}},
		Labels:      map[string]string{"tier": "backend"},
		Annotations: map[string]string{"owner": "shop"},
	}
	dep := d.DeploymentSpec("api:dev")
	svc := d.ServiceSpec("api:dev")
	for name, meta := range map[string][2]map[string]string{
		"deployment": {dep.Labels, dep.Annotations},
		"pod":        {dep.Spec.Template.Labels, dep.Spec.Template.Annotations},
		"service":    {svc.Labels, svc.Annotations},
	} {
		assert.Equal(t, "backend", meta[0]["tier"], name)
		assert.Equal(t, "shop", meta[1]["owner"], name)
	}
	assert.Equal(t, "api", dep.Spec.Template.Labels["app.kubernetes.io/name"])
	assert.Nil(t, (&ServiceDeploy{Name: "w", Ports: Ports{{Port: 80, Host: 80}}}).DeploymentSpec("w").Annotations)
}

// Ports are written as Compose writes them: 8080, "8081:8080" (host on the
// left), or the struct; Host defaults to the container port.
func TestPortUnmarshal(t *testing.T) {
	var ps Ports
	require.NoError(t, yaml.Unmarshal([]byte("[8080, \"8081:8080\", {port: 9090, forward: false}]"), &ps))
	no := false
	assert.Equal(t, Ports{{Port: 8080, Host: 8080}, {Port: 8080, Host: 8081}, {Port: 9090, Host: 9090, Forward: &no}}, ps)
	assert.False(t, ps[2].Forwarded())
	assert.True(t, ps[0].Forwarded())

	for _, bad := range []string{"[http]", "[0]", "[\"70000:80\"]"} {
		var p Ports
		assert.Error(t, yaml.Unmarshal([]byte(bad), &p), bad)
	}
	internal := Port{Port: 80, Host: 80, Expose: &no}
	assert.NoError(t, internal.Validate())
	assert.False(t, internal.Exposed())
	assert.False(t, internal.Forwarded(), "not exposed, not forwarded")
}

// Every port is a container port and a Service port of its own name.
func TestDeploymentSpec_Ports(t *testing.T) {
	d := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 8080, Host: 8081}, {Port: 9090, Host: 9090}}}
	c := d.DeploymentSpec("api:dev").Spec.Template.Spec.Containers[0]
	assert.Equal(t, []corev1.ContainerPort{{Name: "p8080", ContainerPort: 8080, Protocol: corev1.ProtocolTCP}, {Name: "p9090", ContainerPort: 9090, Protocol: corev1.ProtocolTCP}}, c.Ports)
	svc := d.ServiceSpec("api:dev").Spec.Ports
	assert.Len(t, svc, 2)
	assert.Equal(t, int32(9090), svc[1].Port)
	assert.Equal(t, "p9090", svc[1].TargetPort.String())

	no := false
	d.Ports[1].Expose = &no
	assert.Len(t, d.ServiceSpec("api:dev").Spec.Ports, 1, "a container port only")
	assert.Len(t, d.DeploymentSpec("api:dev").Spec.Template.Spec.Containers[0].Ports, 2)
}

// Every running service gets a Service, so others reach it by name, as in
// Compose: a ClusterIP one for its exposed ports, a headless one (its name
// resolving to the pods, any port answering) when it exposes none.
func TestManifests_ServiceAlways(t *testing.T) {
	withPort := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 8080, Host: 8080}}}
	m, err := withPort.Manifests("api:dev")
	require.NoError(t, err)
	require.NotNil(t, m.Service)
	assert.Empty(t, m.Service.Spec.ClusterIP, "a normal Service: the cluster picks its address")
	assert.Len(t, m.Service.Spec.Ports, 1)

	worker := &ServiceDeploy{Name: "worker", Labels: map[string]string{"own": "yes"}}
	m, err = worker.Manifests("worker:dev")
	require.NoError(t, err)
	require.NotNil(t, m.Service, "no ports still gets a name")
	assert.Equal(t, corev1.ClusterIPNone, m.Service.Spec.ClusterIP)
	assert.Empty(t, m.Service.Spec.Ports)
	assert.Equal(t, "worker", m.Service.Name)
	assert.Equal(t, map[string]string{"app.kubernetes.io/name": "worker"}, m.Service.Spec.Selector)
	assert.Equal(t, "yes", m.Service.Labels["own"], "labelled as everything it makes")

	no := false
	unexposed := &ServiceDeploy{Name: "metrics", Ports: Ports{{Port: 9100, Expose: &no}}}
	m, err = unexposed.Manifests("metrics:dev")
	require.NoError(t, err)
	assert.Equal(t, corev1.ClusterIPNone, m.Service.Spec.ClusterIP, "no exposed port: headless")
}

// A health check is written as Compose writes it: a localhost HTTP GET
// becomes httpGet (an image without curl still passes), CMD-SHELL runs
// through sh -c, the flat form is readiness unless as says more, and
// flat and named together are refused.
func TestHealthcheck(t *testing.T) {
	var flat Healthchecks
	require.NoError(t, yaml.Unmarshal([]byte(`{test: ["CMD", "curl", "-f", "http://localhost:8080/health?x=1"], interval: 10s, retries: 3, as: [startup, readiness]}`), &flat))
	d := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 8080, Host: 8080}}, Healthcheck: &flat}
	c := d.DeploymentSpec("api:dev").Spec.Template.Spec.Containers[0]
	require.NotNil(t, c.ReadinessProbe)
	require.NotNil(t, c.StartupProbe)
	assert.Nil(t, c.LivenessProbe)
	assert.Equal(t, "/health?x=1", c.ReadinessProbe.HTTPGet.Path)
	assert.Equal(t, int32(8080), c.ReadinessProbe.HTTPGet.Port.IntVal)
	assert.Equal(t, int32(10), c.ReadinessProbe.PeriodSeconds)
	assert.Equal(t, int32(3), c.ReadinessProbe.FailureThreshold)

	var named Healthchecks
	require.NoError(t, yaml.Unmarshal([]byte(`{liveness: {test: ["CMD-SHELL", "pg_isready -U app"], start_period: 1500ms}}`), &named))
	d.Healthcheck = &named
	c = d.DeploymentSpec("api:dev").Spec.Template.Spec.Containers[0]
	assert.Nil(t, c.ReadinessProbe)
	require.NotNil(t, c.LivenessProbe)
	assert.Equal(t, []string{"sh", "-c", "pg_isready -U app"}, c.LivenessProbe.Exec.Command)
	assert.Equal(t, int32(2), c.LivenessProbe.InitialDelaySeconds, "rounded up")

	var mixed Healthchecks
	assert.ErrorContains(t, yaml.Unmarshal([]byte(`{test: ["CMD", "true"], readiness: {test: ["CMD", "true"]}}`), &mixed), "not both")
	assert.ErrorContains(t, (&Healthchecks{Healthcheck: &Healthcheck{Test: []string{"curl"}}}).Validate(), "start with CMD, CMD-SHELL or NONE")
}

// init runs before the app's container, in order: the app's image when an
// entry names none; a command is required.
func TestDeploymentSpec_Init(t *testing.T) {
	d := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 8080, Host: 8080}}, Init: []InitContainer{
		{Name: "wait-db", Image: "busybox:1.37", Command: []string{"sh", "-c", "until nc -z db 5432; do sleep 1; done"}},
		{Command: []string{"./migrate", "up"}, Env: map[string]string{"DB": "x"}},
	}}
	inits := d.DeploymentSpec("api:dev").Spec.Template.Spec.InitContainers
	require.Len(t, inits, 2)
	assert.Equal(t, "wait-db", inits[0].Name)
	assert.Equal(t, "busybox:1.37", inits[0].Image)
	assert.Equal(t, "init-1", inits[1].Name)
	assert.Equal(t, "api:dev", inits[1].Image, "the app's image")
	assert.Equal(t, []corev1.EnvVar{{Name: "DB", Value: "x"}}, inits[1].Env)
	assert.ErrorContains(t, InitContainer{Name: "x"}.Validate(), "set command")
}

// envFile: the files' variables become a Secret per container, a later file
// winning, loaded with envFrom; an init's is its own.
func TestEnvFile(t *testing.T) {
	dir := t.TempDir()
	base, local := filepath.Join(dir, ".env"), filepath.Join(dir, ".env.local")
	structuredtest.WriteFile(t, base, "DB=one\nNAME=shop\n")
	structuredtest.WriteFile(t, local, "DB=two\n")
	structuredtest.WriteFile(t, filepath.Join(dir, "init.env"), "STEP=migrate\n")
	d := &ServiceDeploy{Name: "api", Ports: Ports{{Port: 8080, Host: 8080}}, EnvFile: EnvFiles{base, local},
		Init: []InitContainer{{Name: "migrate", Command: []string{"./migrate"}, EnvFile: EnvFiles{filepath.Join(dir, "init.env")}}}}

	secrets, err := d.envFileSecrets("api:dev")
	require.NoError(t, err)
	require.Len(t, secrets, 2)
	assert.Equal(t, "api-env", secrets[0].Name)
	assert.Equal(t, map[string][]byte{"DB": []byte("two"), "NAME": []byte("shop")}, secrets[0].Data)
	assert.Equal(t, "api-migrate-env", secrets[1].Name)

	spec := d.DeploymentSpec("api:dev").Spec.Template.Spec
	assert.Equal(t, "api-env", spec.Containers[0].EnvFrom[0].SecretRef.Name)
	assert.Equal(t, "api-migrate-env", spec.InitContainers[0].EnvFrom[0].SecretRef.Name)

	var one EnvFiles
	require.NoError(t, yaml.Unmarshal([]byte(".env"), &one))
	assert.Equal(t, EnvFiles{".env"}, one)
	assert.Equal(t, EnvFiles{filepath.Join("/w", ".env"), "/abs/.env"}, EnvFiles{".env", "/abs/.env"}.ResolvePaths("/w"))
}
