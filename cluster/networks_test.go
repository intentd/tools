package cluster

import (
	"testing"

	"github.com/stretchr/testify/assert"
	networkingv1 "k8s.io/api/networking/v1"
)

// A network's policy selects its members, and lets in only its members,
// from any namespace; it limits ingress alone.
func TestNetworkPolicy(t *testing.T) {
	member := map[string]string{"net.example/backend": "shop"}
	p := NetworkPolicy("shop-backend", "tour", member, map[string]string{"own": "yes"})

	assert.Equal(t, "NetworkPolicy", p.Kind)
	assert.Equal(t, "tour", p.Namespace)
	assert.Equal(t, map[string]string{"own": "yes"}, p.Labels)
	assert.Equal(t, member, p.Spec.PodSelector.MatchLabels)
	assert.Equal(t, []networkingv1.PolicyType{networkingv1.PolicyTypeIngress}, p.Spec.PolicyTypes)
	from := p.Spec.Ingress[0].From
	assert.Len(t, from, 1)
	assert.NotNil(t, from[0].NamespaceSelector)
	assert.Empty(t, from[0].NamespaceSelector.MatchLabels, "any namespace")
	assert.Equal(t, member, from[0].PodSelector.MatchLabels)
}
