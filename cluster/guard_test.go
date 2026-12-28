package cluster

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestGuardDeny(t *testing.T) {
	limited := guard{namespaces: []string{"team-a", "team-b"}}
	for _, tc := range []struct {
		name, method, path string
		allowed            bool
	}{
		{"core namespaced", http.MethodGet, "/api/v1/namespaces/team-a/pods", true},
		{"group namespaced", http.MethodPost, "/apis/apps/v1/namespaces/team-b/deployments", true},
		{"server prefix", http.MethodGet, "/k8s/clusters/c-1/api/v1/namespaces/team-a/pods", true},
		{"read own namespace", http.MethodGet, "/api/v1/namespaces/team-a", true},
		{"version", http.MethodGet, "/version", true},
		{"core discovery", http.MethodGet, "/api/v1", true},
		{"group discovery", http.MethodGet, "/apis/apps/v1", true},
		{"other namespace", http.MethodGet, "/api/v1/namespaces/kube-system/secrets", false},
		{"all namespaces", http.MethodGet, "/api/v1/pods", false},
		{"cluster scoped", http.MethodGet, "/apis/rbac.authorization.k8s.io/v1/clusterroles", false},
		{"list namespaces", http.MethodGet, "/api/v1/namespaces", false},
		{"delete own namespace", http.MethodDelete, "/api/v1/namespaces/team-a", false},
		{"traversal", http.MethodGet, "/api/v1/namespaces/team-a/../kube-system/secrets", false},
		{"server prefix, other namespace", http.MethodGet, "/k8s/api/v1/namespaces/kube-system/pods", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.allowed, limited.deny(tc.method, tc.path) == "")
		})
	}

	readOnly := guard{readOnly: true}
	assert.Empty(t, readOnly.deny(http.MethodGet, "/api/v1/pods"))
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		assert.NotEmpty(t, readOnly.deny(method, "/api/v1/namespaces/default/pods"), method)
	}
}

func TestReadOnlyDeniesConnectSubresources(t *testing.T) {
	readOnly := guard{readOnly: true}
	for path, allowed := range map[string]bool{
		"/api/v1/namespaces/a/pods/p/exec":            false,
		"/api/v1/namespaces/a/pods/p/attach":          false,
		"/api/v1/namespaces/a/pods/p/portforward":     false,
		"/api/v1/namespaces/a/services/s/proxy/admin": false,
		"/api/v1/nodes/n/proxy/run":                   false,
		"/api/v1/namespaces/a/pods/p/log":             true,
		"/api/v1/namespaces/a/services/proxy":         true,
		"/api/v1/namespaces/proxy/pods":               true,
	} {
		assert.Equal(t, allowed, readOnly.deny(http.MethodGet, path) == "", path)
	}
}

func TestGuardAppliesToEveryClient(t *testing.T) {
	prod, hits := newCountingAPIServer(t)
	path := writeTwoContextKubeconfig(t, prod.URL, prod.URL)

	cm := New(WithNamespaces("team-a"), WithReadOnly(true))
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", path))
	assert.Equal(t, "team-a", cm.GetCurrentNamespace())
	hits.Store(0)

	client, err := cm.GetCurrentClient()
	require.NoError(t, err)
	_, err = client.CoreV1().Secrets("kube-system").List(t.Context(), metav1.ListOptions{})
	assert.True(t, apierrors.IsForbidden(err), "%v", err)
	_, err = client.CoreV1().Pods("team-a").Create(t.Context(), &corev1.Pod{}, metav1.CreateOptions{})
	assert.ErrorContains(t, err, "read-only")

	dyn, err := cm.GetCurrentDynamicClient()
	require.NoError(t, err)
	// A resource name chosen to smuggle another namespace into the path.
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "namespaces/kube-system/secrets"}
	_, err = dyn.Resource(gvr).List(t.Context(), metav1.ListOptions{})
	assert.True(t, apierrors.IsForbidden(err), "%v", err)

	assert.Zero(t, hits.Load(), "refused requests must not reach the API server")
}
