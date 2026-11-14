package cluster

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/intentd/tools/resolver"
)

func decodeImages(t *testing.T, doc string) Services {
	t.Helper()
	var services Services
	require.NoError(t, yaml.Unmarshal([]byte(doc), &services))
	return services
}

// Each row is the entry with its templates resolved: a templated port
// decodes as a number, a templated name is slugified, ${{ … }} is left for
// the run, and the entries around it pass through.
func TestImagesExpandForEach(t *testing.T) {
	services := decodeImages(t, `
worker: worker:dev
api:
  name: "api-{{ .item.ref }}"
  forEach:
    items:
      - { ref: main, port: 8080 }
      - { ref: release/1.3, port: 8081 }
  image: "api:{{ .item.port }}"
  git: { url: https://github.com/acme/api.git, ref: "{{ .item.ref }}" }
  build: { context: ., args: { VERSION: "{{ .item.ref }}", TOKEN: "${{ env.TOKEN }}" } }
  ports: ["{{ .item.port }}"]
  env: { DATABASE_URL: "${{ ecosystem.postgres.url }}" }
`)
	got, err := services.ExpandForEach(resolver.NewWithFunctions(nil))
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "worker:dev", got[0].Image)
	assert.Equal(t, "worker", got[0].Name, "the key")
	assert.Nil(t, got[0].Row)

	main, rel := got[1], got[2]
	assert.Equal(t, "api-main", main.Name)
	assert.Equal(t, "api-release-1-3", rel.Name, "slugified")
	assert.Equal(t, "api:8081", rel.Image)
	assert.Equal(t, "release/1.3", rel.Git.Ref)
	assert.Equal(t, int32(8081), rel.Deploy.Ports[0].Port, "a templated port decodes as one")
	assert.Equal(t, "release/1.3", rel.Build.Args["VERSION"])
	assert.Equal(t, "${{ env.TOKEN }}", rel.Build.Args["TOKEN"], "contexts are the run's")
	assert.Equal(t, "${{ ecosystem.postgres.url }}", rel.Deploy.Env["DATABASE_URL"])
	assert.Equal(t, &ServiceRow{Entry: 1, Index: 1, Base: "api"}, rel.Row)
	assert.Nil(t, main.ForEach)
}

// Without a name, a forEach service's rows are <key>-<index>, the key their
// base; a matrix row is a map like an item.
func TestImagesExpandForEach_DefaultNames(t *testing.T) {
	services := decodeImages(t, `
payments:
  forEach:
    matrix: { dockerfile: [Dockerfile, Dockerfile.prod] }
  git: { url: "git@github.com:acme/payments-api.git" }
  build: { context: ., dockerfile: "{{ .item.dockerfile }}" }
`)
	got, err := services.ExpandForEach(resolver.NewWithFunctions(nil))
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "payments-0", got[0].Name)
	assert.Equal(t, "payments-1", got[1].Name)
	assert.Equal(t, "Dockerfile.prod", got[1].Build.Dockerfile)
	assert.Equal(t, "payments", got[1].Row.Base)
}

// The map: the key is the name, a string is the image, include names files
// in place; a name outside forEach, or a plain one in it, is an error.
func TestServicesUnmarshal(t *testing.T) {
	services := decodeImages(t, `
redis: redis:7
include: [./a.yaml, ./b.yaml]
api: { build: { context: ./api }, ports: [8080], containerName: app }
`)
	require.Len(t, services, 4)
	// The short form runs, as in Compose.
	assert.Equal(t, Service{Name: "redis", Image: "redis:7", Deploy: &ServiceDeploy{}}, services[0])
	assert.Equal(t, "./a.yaml", services[1].Include)
	assert.Equal(t, "./b.yaml", services[2].Include)
	assert.Equal(t, "api", services[3].Name)
	assert.Equal(t, "app", services[3].Deploy.ContainerName)

	for doc, want := range map[string]string{
		"- redis:7\n":                  "services is a map",
		"api: { name: x, image: a }\n": "the key is its name",
		"api: { name: x, forEach: {items: [a]}, image: a }\n": "templates its rows' names",
		"api: { include: ./x.yaml }\n":                        "include goes beside the services",
		"api: { image: a, nope: 1 }\n":                        "nope",
		"api: { image: a, deploy: {ports: [80]} }\n":          "go on the service itself now",
		"api: { image: a, run: false, ports: [80] }\n":        "run: false only builds or loads",
	} {
		var s Services
		assert.ErrorContains(t, yaml.Unmarshal([]byte(doc), &s), want, doc)
	}
}

// A template reading what a row doesn't have fails, naming the row; so does
// a forEach shape that makes no rows.
func TestImagesExpandForEach_Errors(t *testing.T) {
	_, err := decodeImages(t, `
x:
  forEach: { items: [a] }
  image: "x:{{ .spec.version }}"
`).ExpandForEach(resolver.NewWithFunctions(nil))
	assert.ErrorContains(t, err, "services.x forEach row 0")
	assert.ErrorContains(t, err, "a row doesn't have")

	_, err = decodeImages(t, "x: { forEach: {}, image: x }\n").ExpandForEach(resolver.NewWithFunctions(nil))
	assert.ErrorContains(t, err, "set items or matrix")
}

// A service runs unless it says run: false, which only builds or loads its
// image; its run settings sit on the service itself.
func TestServiceRun(t *testing.T) {
	services := decodeImages(t, `
web: { image: nginx:1.27, ports: [80], env: { A: b } }
worker: { image: worker:dev }
tools: { image: tools:dev, run: false }
`)
	require.Len(t, services, 3)
	require.NotNil(t, services[0].Deploy)
	assert.Len(t, services[0].Deploy.Ports, 1)
	assert.NotNil(t, services[1].Deploy, "no ports still runs: a worker")
	assert.Nil(t, services[2].Deploy, "run: false only loads")
}
