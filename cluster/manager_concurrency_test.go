package cluster

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/basebandit/kai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

// Meaningful only under -race, which CI always uses.
func TestManagerConcurrentUse(t *testing.T) {
	cm := New()
	for i := range 4 {
		name := fmt.Sprintf("ctx-%d", i)
		cm.clients[name] = fake.NewClientset()
		cm.contexts[name] = &kai.ContextInfo{Name: name}
	}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 100 {
				name := fmt.Sprintf("ctx-%d", (i+j)%4)
				extra := fmt.Sprintf("tmp-%d-%d", i, j)
				_ = cm.SetCurrentContext(name)
				_, _ = cm.GetCurrentClient()
				_, _ = cm.GetContextInfo(name)
				_ = cm.ListContexts()
				_ = cm.ListClusters()
				_ = cm.ListPortForwards()
				cm.SetCurrentNamespace(extra)
				_ = cm.GetCurrentNamespace()
				_ = cm.RenameContext(name, extra)
				_ = cm.RenameContext(extra, name)
			}
		})
	}
	wg.Wait()

	assert.Len(t, cm.ListContexts(), 4)
}

func TestStartPortForwardFailsFast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()

	cm := New()
	cm.currentContext = testContext
	cm.restConfigs[testContext] = &rest.Config{Host: srv.URL}
	cm.clients[testContext] = fake.NewClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: defaultNamespace},
	})

	start := time.Now()
	_, err := cm.StartPortForward(t.Context(), defaultNamespace, "pod", "web", 0, 80)
	require.ErrorContains(t, err, "failed to forward ports")
	assert.Less(t, time.Since(start), 5*time.Second)
	assert.Empty(t, cm.ListPortForwards())
}
