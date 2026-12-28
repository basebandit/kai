package cluster

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/tools/clientcmd"
)

func writeContextFile(t *testing.T, name, server, current string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, fmt.Appendf(nil, `apiVersion: v1
kind: Config
current-context: %[3]q
contexts:
- name: %[1]s
  context: {cluster: %[1]s, user: %[1]s}
clusters:
- name: %[1]s
  cluster: {server: %[2]q}
users:
- name: %[1]s
  user: {token: t}
`, name, server, current), 0o600))
	return path
}

func TestKubeconfigEnvMergesFiles(t *testing.T) {
	srv, _ := newCountingAPIServer(t)
	a := writeContextFile(t, "a", srv.URL, "a")
	b := writeContextFile(t, "b", srv.URL, "")
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv(clientcmd.RecommendedConfigPathEnvVar,
		a+string(filepath.ListSeparator)+missing+string(filepath.ListSeparator)+b)

	cm := New()
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", ""))
	assert.Equal(t, "local-a", cm.GetCurrentContext())

	info, err := cm.GetContextInfo("local-b")
	require.NoError(t, err)
	assert.Equal(t, b, info.ConfigPath)

	// Like kubectl, the switch is stored where current-context already lives.
	require.NoError(t, cm.SetCurrentContext("local-b"))
	saved, err := clientcmd.LoadFromFile(a)
	require.NoError(t, err)
	assert.Equal(t, "b", saved.CurrentContext)
	assert.Len(t, saved.Contexts, 1, "contexts must stay in their own files")
}

func TestKubeconfigDefaultsToHome(t *testing.T) {
	t.Setenv(clientcmd.RecommendedConfigPathEnvVar, "")
	home := clientcmd.RecommendedHomeFile
	assert.True(t, strings.HasSuffix(filepath.ToSlash(home), ".kube/config"), home)

	srv, _ := newCountingAPIServer(t)
	clientcmd.RecommendedHomeFile = writeContextFile(t, "home", srv.URL, "home")
	t.Cleanup(func() { clientcmd.RecommendedHomeFile = home })

	cm := New()
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", ""))
	assert.Equal(t, "local-home", cm.GetCurrentContext())
}

func TestKubeconfigDefaultMissing(t *testing.T) {
	t.Setenv(clientcmd.RecommendedConfigPathEnvVar, filepath.Join(t.TempDir(), "missing"))
	assert.ErrorContains(t, New().LoadKubeConfig(t.Context(), "local", ""), "no kubeconfig found")
}

func TestPing(t *testing.T) {
	srv, _ := newCountingAPIServer(t)
	cm := New()
	require.Error(t, cm.Ping(t.Context()), "no context loaded")
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", writeContextFile(t, "a", srv.URL, "a")))
	require.NoError(t, cm.Ping(t.Context()))
	srv.Close()
	assert.Error(t, cm.Ping(t.Context()))
}

func TestStopAllPortForwards(t *testing.T) {
	cm := New()
	stop := make(chan struct{})
	cm.addPortForward(&PortForwardSession{stopChan: stop})
	cm.StopAllPortForwards()
	assert.Empty(t, cm.ListPortForwards())
	_, open := <-stop
	assert.False(t, open)
}
