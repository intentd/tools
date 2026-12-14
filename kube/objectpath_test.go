package kube

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestCheckObjectPath_BuiltIn(t *testing.T) {
	deployment := schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
	configMap := schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}

	for _, path := range []string{
		"spec.replicas",
		".spec.replicas",
		"metadata.namespace",
		"metadata.labels.team",                               // a map's keys are anything
		"spec.template.spec.containers",                      // a list
		"spec.template.spec.containers.image",                // a list's fields directly
		"spec.template.spec.containers[0].image",             // or through an index
		"spec.template.spec.containers.resources.limits.cpu", // a quantity has a shape of its own
		"metadata.creationTimestamp",
		"apiVersion",
		"inputs.region", // rooted elsewhere: not checked
		"request.schedule",
	} {
		assert.NoError(t, CheckObjectPath(deployment, "", path), path)
	}
	assert.NoError(t, CheckObjectPath(configMap, "", "data.key"))

	for path, says := range map[string]string{
		"metadata.labelz.team":                   `ObjectMeta has no field "labelz"`,
		"spec.replicaz":                          `DeploymentSpec has no field "replicaz"`,
		"spec.template.spec.containers[0].imag":  `Container has no field "imag"`,
		"spec.replicas.count":                    `"count" is under a int32`,
		"status.readyReplicas.value":             `"value" is under a int32`,
		"spec.template.metadata.annotationz.foo": `ObjectMeta has no field "annotationz"`,
	} {
		err := CheckObjectPath(deployment, "", path)
		if assert.Error(t, err, path) {
			assert.Contains(t, err.Error(), says, path)
		}
	}
}

func TestCheckObjectPath_Custom(t *testing.T) {
	widget := schema.GroupVersionKind{Group: "example.com", Version: "v1", Kind: "Widget"}
	crdFile := writeTemp(t, minimalCRD)

	for _, path := range []string{
		"spec.image",
		"spec.scaling.min",
		"spec.observability.logging.level",
		"status.anything", // preserve-unknown-fields, and status isn't read from the file
		"metadata.name",
	} {
		assert.NoError(t, CheckObjectPath(widget, crdFile, path), path)
	}
	assert.NoError(t, CheckObjectPath(widget, "", "spec.anything"), "no crdFile: spec is not checked")

	err := CheckObjectPath(widget, crdFile, "spec.scaling.mni")
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), `no field "mni"`)
		assert.Contains(t, err.Error(), "min")
	}
	err = CheckObjectPath(widget, "", "metadata.labelz.team")
	if assert.Error(t, err, "metadata is checked without a crdFile") {
		assert.Contains(t, err.Error(), `no field "labelz"`)
	}
}
