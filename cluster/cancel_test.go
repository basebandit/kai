package cluster

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// newStallingAPIServer answers discovery the way clusters before 1.26 do, one
// request per API group. While stall is set, it holds back requests for path.
func newStallingAPIServer(t *testing.T, path string) (url string, stall *atomic.Bool, reached chan struct{}) {
	t.Helper()
	stall = &atomic.Bool{}
	reached = make(chan struct{}, 10)
	replies := map[string]any{
		"/version": map[string]string{"major": "1", "minor": "25", "gitVersion": "v1.25.0"},
		"/api":     metav1.APIVersions{Versions: []string{"v1"}},
		"/apis": metav1.APIGroupList{Groups: []metav1.APIGroup{{
			Name:     "apps",
			Versions: []metav1.GroupVersionForDiscovery{{GroupVersion: "apps/v1", Version: "v1"}},
		}}},
		"/api/v1": metav1.APIResourceList{GroupVersion: "v1", APIResources: []metav1.APIResource{
			{Name: "configmaps", Kind: "ConfigMap", Namespaced: true},
		}},
		"/apis/apps/v1": metav1.APIResourceList{GroupVersion: "apps/v1", APIResources: []metav1.APIResource{
			{Name: "deployments", Kind: "Deployment", Namespaced: true},
		}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if stall.Load() && r.URL.Path == path {
			reached <- struct{}{}
			<-r.Context().Done()
			return
		}
		reply, ok := replies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, stall, reached
}

func cancelWhen(reached <-chan struct{}) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-reached
		cancel()
	}()
	return ctx
}

func TestLoadKubeConfigStopsWithItsContext(t *testing.T) {
	url, stall, reached := newStallingAPIServer(t, "/version")
	stall.Store(true)

	start := time.Now()
	err := New().LoadKubeConfig(cancelWhen(reached), "local", writeKubeconfig(t, "good", url))
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestCancelledDiscoveryIsNotRemembered(t *testing.T) {
	url, stall, reached := newStallingAPIServer(t, "/apis/apps/v1")
	cm := New()
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", writeKubeconfig(t, "good", url)))
	dyn, err := cm.GetCurrentDynamicClient()
	require.NoError(t, err)
	mapper, err := cm.GetCurrentRESTMapper()
	require.NoError(t, err)

	deployment := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"name": "web"},
	}}

	stall.Store(true)
	_, _, err = resourceFor(cancelWhen(reached), dyn, mapper, deployment, "", cm)
	require.Error(t, err)

	stall.Store(false)
	_, _, err = resourceFor(t.Context(), dyn, mapper, deployment, "", cm)
	assert.NoError(t, err, "one cancelled call must not hide Deployments from the next")
}
