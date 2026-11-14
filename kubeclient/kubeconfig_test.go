package kubeclient_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/intentd/tools/kubeclient"
	"github.com/intentd/tools/structured/structuredtest"
)

const kubeconfig = `apiVersion: v1
kind: Config
current-context: one
clusters:
  - { name: one, cluster: { server: "https://one.example:6443" } }
  - { name: two, cluster: { server: "https://two.example:6443" } }
users:
  - { name: u, user: { token: t } }
contexts:
  - { name: one, context: { cluster: one, user: u } }
  - { name: two, context: { cluster: two, user: u } }
`

// The current context when none is named, the named one otherwise, and
// ErrNoContext for one the kubeconfig doesn't have.
func TestRESTConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	structuredtest.WriteFile(t, path, kubeconfig)
	t.Setenv("KUBECONFIG", path)

	for ctx, want := range map[string]string{"": "https://one.example:6443", "two": "https://two.example:6443"} {
		cfg, err := kubeclient.RESTConfig(ctx)
		if err != nil || cfg.Host != want {
			t.Errorf("RESTConfig(%q) = %v, %v; want host %s", ctx, cfg, err, want)
		}
	}
	if _, _, err := kubeclient.Clientset("gone"); !errors.Is(err, kubeclient.ErrNoContext) {
		t.Errorf("err = %v, want ErrNoContext", err)
	}
}
