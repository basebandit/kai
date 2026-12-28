package cluster

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/basebandit/kai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/clientcmd"
)

// newCountingAPIServer returns a minimal API server that counts requests.
func newCountingAPIServer(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/version" {
			_, _ = fmt.Fprint(w, `{"major":"1","minor":"34","gitVersion":"v1.34.0"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"kind":"List","apiVersion":"v1","metadata":{},"items":[]}`)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// writeTwoContextKubeconfig writes a kubeconfig whose context names share a
// suffix ("prod" and "foo-prod") and whose current-context is "prod".
func writeTwoContextKubeconfig(t *testing.T, prodURL, fooURL string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	content := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: prod
contexts:
- name: prod
  context: {cluster: prod, user: u}
- name: foo-prod
  context: {cluster: foo-prod, user: u}
clusters:
- name: prod
  cluster: {server: %q}
- name: foo-prod
  cluster: {server: %q}
users:
- name: u
  user: {token: t}
`, prodURL, fooURL)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestSwitchContextChangesCluster(t *testing.T) {
	prod, prodHits := newCountingAPIServer(t)
	foo, fooHits := newCountingAPIServer(t)
	path := writeTwoContextKubeconfig(t, prod.URL, foo.URL)

	cm := New()
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", path))
	assert.Equal(t, "local-prod", cm.GetCurrentContext())
	assert.Equal(t, prod.URL, cm.restConfigs["local-prod"].Host)
	assert.Equal(t, foo.URL, cm.restConfigs["local-foo-prod"].Host)

	require.NoError(t, cm.SetCurrentContext("local-foo-prod"))
	prodHits.Store(0)
	fooHits.Store(0)

	client, err := cm.GetCurrentClient()
	require.NoError(t, err)
	_, err = client.CoreV1().Pods("default").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	assert.Zero(t, prodHits.Load(), "request must not reach the previous cluster")
	assert.Equal(t, int64(1), fooHits.Load())

	saved, err := clientcmd.LoadFromFile(path)
	require.NoError(t, err)
	assert.Equal(t, "foo-prod", saved.CurrentContext, "exact name, not a suffix match")
}

func TestSwitchContextAfterRename(t *testing.T) {
	prod, _ := newCountingAPIServer(t)
	foo, _ := newCountingAPIServer(t)
	path := writeTwoContextKubeconfig(t, prod.URL, foo.URL)

	cm := New()
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", path))
	require.NoError(t, cm.RenameContext("local-foo-prod", "staging"))
	require.NoError(t, cm.SetCurrentContext("staging"))

	saved, err := clientcmd.LoadFromFile(path)
	require.NoError(t, err)
	assert.Equal(t, "foo-prod", saved.CurrentContext)
}

func TestSwitchContextInClusterHasNoFileToWrite(t *testing.T) {
	cm := New()
	cm.clients["in-cluster"] = fake.NewClientset()
	cm.contexts["in-cluster"] = &kai.ContextInfo{Name: "in-cluster"}

	require.NoError(t, cm.SetCurrentContext("in-cluster"))
	assert.Equal(t, "in-cluster", cm.GetCurrentContext())
}

func TestFailedSwitchLeavesStateUnchanged(t *testing.T) {
	prod, _ := newCountingAPIServer(t)
	foo, _ := newCountingAPIServer(t)
	path := writeTwoContextKubeconfig(t, prod.URL, foo.URL)

	cm := New()
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", path))
	require.NoError(t, os.Remove(path))

	require.Error(t, cm.SetCurrentContext("local-foo-prod"))
	assert.Equal(t, "local-prod", cm.GetCurrentContext())
	assert.True(t, cm.contexts["local-prod"].IsActive)
	assert.False(t, cm.contexts["local-foo-prod"].IsActive)
}

func TestNoClientWithoutActiveContext(t *testing.T) {
	cm := New()
	cm.clients["other"] = fake.NewClientset()

	_, err := cm.GetCurrentClient()
	assert.ErrorContains(t, err, "no active context")
}

func TestRequestTimeoutAppliesToEveryContext(t *testing.T) {
	prod, _ := newCountingAPIServer(t)
	foo, _ := newCountingAPIServer(t)

	cm := New(WithRequestTimeout(7e9))
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", writeTwoContextKubeconfig(t, prod.URL, foo.URL)))
	for name, cfg := range cm.restConfigs {
		assert.Equal(t, cm.RequestTimeout(), cfg.Timeout, name)
	}
}

// writeKubeconfig writes a kubeconfig with a usable context "good" and a
// context "bad" whose CA file does not exist.
func writeKubeconfig(t *testing.T, current, goodURL string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	content := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: %s
contexts:
- name: good
  context: {cluster: good, user: u}
- name: bad
  context: {cluster: bad, user: u}
clusters:
- name: good
  cluster: {server: %q}
- name: bad
  cluster: {server: "https://127.0.0.1:1", certificate-authority: /does/not/exist}
users:
- name: u
  user: {token: t}
`, current, goodURL)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestLoadKubeConfigWithUnusableContext(t *testing.T) {
	srv, _ := newCountingAPIServer(t)

	t.Run("skipped when it is not current", func(t *testing.T) {
		cm := New()
		require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", writeKubeconfig(t, "good", srv.URL)))
		assert.Equal(t, "local-good", cm.GetCurrentContext())
		assert.NotContains(t, cm.contexts, "local-bad")
	})

	t.Run("an error when it is current", func(t *testing.T) {
		cm := New()
		require.Error(t, cm.LoadKubeConfig(t.Context(), "local", writeKubeconfig(t, "bad", srv.URL)))
		assert.Empty(t, cm.contexts)
	})
}

func TestLoadKubeConfigUnreachableCluster(t *testing.T) {
	srv, _ := newCountingAPIServer(t)
	path := writeKubeconfig(t, "good", srv.URL)
	srv.Close()

	cm := New()
	require.ErrorContains(t, cm.LoadKubeConfig(t.Context(), "local", path), "failed to connect to cluster")
	assert.Empty(t, cm.contexts)
}

func TestDynamicClientWithoutActiveContext(t *testing.T) {
	cm := New()
	_, err := cm.GetCurrentDynamicClient()
	require.ErrorContains(t, err, "load_kubeconfig")

	srv, _ := newCountingAPIServer(t)
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", writeKubeconfig(t, "good", srv.URL)))
	_, err = cm.GetCurrentDynamicClient()
	require.NoError(t, err)

	cm.currentContext = ""
	_, err = cm.GetCurrentDynamicClient()
	require.ErrorContains(t, err, "switch_context")
}
