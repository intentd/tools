package cluster

import (
	"reflect"
	"testing"
)

// On kind metrics-server skips the kubelets' self-signed certificates.
func TestMetricsServerRelease(t *testing.T) {
	if got := MetricsServerRelease(true).Values["args"]; !reflect.DeepEqual(got, []string{"--kubelet-insecure-tls"}) {
		t.Errorf("kind: args = %v", got)
	}
	if MetricsServerRelease(false).Values != nil {
		t.Error("not kind: no args")
	}
	if MetricsServerRelease(false).Namespace != "kube-system" {
		t.Error("in kube-system")
	}
}
