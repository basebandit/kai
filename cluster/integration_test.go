//go:build integration

package cluster

import (
	"context"
	"os"
	"regexp"
	"testing"

	"github.com/basebandit/kai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// These tests need a real API server, because client-go's fakes do not implement
// field ownership or pagination. They create and delete a namespace of their own:
//
//	KAI_TEST_KUBECONFIG=/path/to/kubeconfig go test -tags integration ./cluster

func integrationManager(t *testing.T) (*Manager, string) {
	t.Helper()
	path := os.Getenv("KAI_TEST_KUBECONFIG")
	if path == "" {
		t.Skip("KAI_TEST_KUBECONFIG is not set")
	}

	cm := New()
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "it", path))
	client, err := cm.GetCurrentClient()
	require.NoError(t, err)

	ns, err := client.CoreV1().Namespaces().Create(t.Context(),
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "kai-it-"}}, metav1.CreateOptions{})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = client.CoreV1().Namespaces().Delete(context.Background(), ns.Name, metav1.DeleteOptions{})
	})
	cm.SetCurrentNamespace(ns.Name)
	return cm, ns.Name
}

func TestIntegrationApplyRespectsOtherManagers(t *testing.T) {
	cm, ns := integrationManager(t)
	ctx := t.Context()
	client, err := cm.GetCurrentClient()
	require.NoError(t, err)

	_, err = client.CoreV1().ConfigMaps(ns).Create(ctx, &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "shared"},
		Data:       map[string]string{"theirs": "1", "contested": "theirs"},
	}, metav1.CreateOptions{FieldManager: "helm"})
	require.NoError(t, err)

	manifest := func(data string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: shared}\ndata: " + data + "\n"
	}

	_, err = (&Apply{Manifest: manifest(`{ours: "1"}`)}).Run(ctx, cm)
	require.NoError(t, err)
	got, err := client.CoreV1().ConfigMaps(ns).Get(ctx, "shared", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"theirs": "1", "contested": "theirs", "ours": "1"}, got.Data)

	contested := manifest(`{ours: "1", contested: ours}`)
	_, err = (&Apply{Manifest: contested}).Run(ctx, cm)
	require.Error(t, err)
	assert.True(t, apierrors.IsConflict(err))
	assert.Contains(t, err.Error(), "helm")

	_, err = (&Apply{Manifest: contested, Force: true}).Run(ctx, cm)
	require.NoError(t, err)
	got, err = client.CoreV1().ConfigMaps(ns).Get(ctx, "shared", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, "ours", got.Data["contested"])
}

func TestIntegrationListPages(t *testing.T) {
	cm, ns := integrationManager(t)
	client, err := cm.GetCurrentClient()
	require.NoError(t, err)
	for _, name := range []string{"a", "b", "c"} {
		_, err := client.CoreV1().Secrets(ns).Create(t.Context(),
			&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "page-" + name}}, metav1.CreateOptions{})
		require.NoError(t, err)
	}

	list := func(token string) string {
		out, err := (&Secret{Namespace: ns, Page: kai.Page{Limit: 2, Continue: token}}).List(t.Context(), cm, false, "")
		require.NoError(t, err)
		return out
	}

	first := list("")
	assert.Contains(t, first, "page-b")
	assert.NotContains(t, first, "page-c")
	token := regexp.MustCompile(`continue="([^"]+)"`).FindStringSubmatch(first)
	require.Len(t, token, 2)

	second := list(token[1])
	assert.Contains(t, second, "page-c")
	assert.NotContains(t, second, "page-b")
	assert.NotContains(t, second, "continue=")
}
