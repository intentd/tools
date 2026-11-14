package kubeclient

import (
	"errors"
	"fmt"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// ErrNoContext is a named context the kubeconfig doesn't have: one never
// added, or whose cluster was deleted.
var ErrNoContext = errors.New("not in the kubeconfig")

// RESTConfig is the REST config of kubeconfig context kubeContext, the
// current one when it is empty. The kubeconfig is read, never changed. A
// named context the kubeconfig doesn't have is ErrNoContext.
func RESTConfig(kubeContext string) (*rest.Config, error) {
	loader := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: kubeContext},
	)
	if kubeContext != "" {
		if raw, err := loader.RawConfig(); err == nil {
			if _, ok := raw.Contexts[kubeContext]; !ok {
				return nil, fmt.Errorf("context %s: %w", kubeContext, ErrNoContext)
			}
		}
	}
	cfg, err := loader.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("kubeconfig: %w", err)
	}
	return cfg, nil
}

// Clientset is a typed client for kubeContext, as RESTConfig reads it, with
// its config.
func Clientset(kubeContext string) (*rest.Config, kubernetes.Interface, error) {
	cfg, err := RESTConfig(kubeContext)
	if err != nil {
		return nil, nil, err
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("context %q: %w", kubeContext, err)
	}
	return cfg, cs, nil
}
