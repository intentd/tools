package cluster

import (
	"context"

	"github.com/intentd/tools/kubeclient"
)

// LocalClient builds a kubeclient from the local kubeconfig.
// When kubectx is empty the current context is used.
func LocalClient(ctx context.Context, kubectx string) (kubeclient.Interface, error) {
	restCfg, err := kubeclient.RESTConfig(kubectx)
	if err != nil {
		return nil, err
	}
	return kubeclient.NewFromConfig(ctx, restCfg, nil)
}

// WithLabels is an own's labels with the caller's added; its own win.
func WithLabels(own, caller map[string]string) map[string]string {
	if len(caller) == 0 {
		return own
	}
	out := make(map[string]string, len(own)+len(caller))
	for k, v := range caller {
		out[k] = v
	}
	for k, v := range own {
		out[k] = v
	}
	return out
}
