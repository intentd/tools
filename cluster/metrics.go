package cluster

import (
	"context"
	"fmt"
	"strings"

	"github.com/intentd/tools/command"
)

const (
	metricsInstallURL = "https://github.com/kubernetes-sigs/metrics-server#installation"
	// MetricsHelmRepo is the metrics-server chart's repository.
	MetricsHelmRepo = "https://kubernetes-sigs.github.io/metrics-server/"
)

// MetricsServerRelease is metrics-server as jig installs it, in kube-system:
// on kind, whose kubelets serve self-signed certificates, with
// --kubelet-insecure-tls.
func MetricsServerRelease(kind bool) HelmRelease {
	h := HelmRelease{Repo: MetricsHelmRepo, Chart: "metrics-server", Release: "metrics-server", Namespace: "kube-system"}
	if kind {
		h.Values = map[string]any{"args": []string{"--kubelet-insecure-tls"}}
	}
	return h
}

// EnsureMetricsServer ensures the Kubernetes metrics-server is installed in
// the current context: when its Deployment isn't in kube-system, one Helm
// install (MetricsServerRelease, kind when the context is kind's). Failures
// are non-fatal: the user is pointed to installing it by hand instead.
func EnsureMetricsServer() error {
	ctx := context.Background()
	installed := command.Args("kubectl", "get", "deployment", "metrics-server", "-n", "kube-system", "-o", "name")
	if command.Succeeds(ctx, installed) {
		return nil
	}

	spin := startSpinner("Installing metrics-server...")
	current, err := command.Output(ctx, command.Args("kubectl", "config", "current-context"))
	if err != nil {
		spin.Failure()
		fmt.Printf("  %s Could not determine current context: %v\n", warningMark(), err)
		fmt.Printf("  %s Install metrics-server manually: %s\n", infoMark(), metricsInstallURL)
		return nil
	}
	if err := HelmInstall(ctx, MetricsServerRelease(strings.HasPrefix(current, "kind-"))); err != nil {
		spin.Failure()
		fmt.Printf("  %s Failed to install metrics-server: %v\n", warningMark(), err)
		fmt.Printf("  %s Install manually: %s\n", infoMark(), metricsInstallURL)
		return nil
	}
	spin.Success()
	return nil
}
