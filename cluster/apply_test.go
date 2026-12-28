package cluster

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"
)

// applyDiscovery advertises configmaps (namespaced) and namespaces (cluster)
// so the REST mapper can resolve both scopes during apply.
func applyDiscovery() []*metav1.APIResourceList {
	return []*metav1.APIResourceList{{
		GroupVersion: "v1",
		APIResources: []metav1.APIResource{
			{Name: "configmaps", Namespaced: true, Kind: "ConfigMap"},
			{Name: "namespaces", Namespaced: false, Kind: "Namespace"},
		},
	}}
}

func uObj(apiVersion, kind, name, ns string) *unstructured.Unstructured {
	md := map[string]interface{}{"name": name}
	if ns != "" {
		md["namespace"] = ns
	}
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata":   md,
	}}
}

var applyListKinds = map[schema.GroupVersionResource]string{
	{Group: "", Version: "v1", Resource: "configmaps"}: "ConfigMapList",
	{Group: "", Version: "v1", Resource: "namespaces"}: "NamespaceList",
}

const applyManifest = `apiVersion: v1
kind: ConfigMap
metadata:
  name: cm1
data:
  key: value
---
apiVersion: v1
kind: Namespace
metadata:
  name: team-a
`

func TestApplyRun(t *testing.T) {
	ctx := context.Background()

	fakeClient := fake.NewSimpleClientset()
	fakeClient.Resources = applyDiscovery()
	dyn := testmocks.NewDynamicClient(applyListKinds)

	mockCM := testmocks.NewMockClusterManager()
	mockCM.On("GetCurrentRESTMapper").Return(testmocks.NewRESTMapper(fakeClient.Discovery()), nil)
	mockCM.On("GetCurrentDynamicClient").Return(dyn, nil)
	mockCM.On("GetCurrentNamespace").Return(defaultNamespace)

	result, err := (&Apply{Manifest: applyManifest}).Run(ctx, mockCM)
	assert.NoError(t, err)
	assert.Contains(t, result, "Applied 2 object(s)")
	assert.Contains(t, result, "ConfigMap default/cm1 applied")
	assert.Contains(t, result, "Namespace team-a applied")

	// Namespaced object landed in the current namespace.
	cmGVR := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	got, err := dyn.Resource(cmGVR).Namespace(defaultNamespace).Get(ctx, "cm1", metav1.GetOptions{})
	assert.NoError(t, err)
	assert.Equal(t, "cm1", got.GetName())
}

func TestApplyUpdate(t *testing.T) {
	ctx := context.Background()

	fakeClient := fake.NewSimpleClientset()
	fakeClient.Resources = applyDiscovery()

	cmGVR := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	dyn := testmocks.NewDynamicClient(applyListKinds)
	_, err := dyn.Resource(cmGVR).Namespace(defaultNamespace).Create(ctx, uObj("v1", "ConfigMap", "cm1", defaultNamespace), metav1.CreateOptions{})
	assert.NoError(t, err)

	mockCM := testmocks.NewMockClusterManager()
	mockCM.On("GetCurrentRESTMapper").Return(testmocks.NewRESTMapper(fakeClient.Discovery()), nil)
	mockCM.On("GetCurrentDynamicClient").Return(dyn, nil)
	mockCM.On("GetCurrentNamespace").Return(defaultNamespace)

	// Re-applying an existing object succeeds.
	manifest := `apiVersion: v1
kind: ConfigMap
metadata:
  name: cm1
data:
  key: changed
`
	result, err := (&Apply{Manifest: manifest}).Run(ctx, mockCM)
	assert.NoError(t, err)
	assert.Contains(t, result, "ConfigMap default/cm1 applied")
}

func TestApplyNamespaceOverride(t *testing.T) {
	ctx := context.Background()

	fakeClient := fake.NewSimpleClientset()
	fakeClient.Resources = applyDiscovery()
	dyn := testmocks.NewDynamicClient(applyListKinds)

	mockCM := testmocks.NewMockClusterManager()
	mockCM.On("GetCurrentRESTMapper").Return(testmocks.NewRESTMapper(fakeClient.Discovery()), nil)
	mockCM.On("GetCurrentDynamicClient").Return(dyn, nil)

	// Override applies to a namespaced doc that omits metadata.namespace; current
	// namespace must not be consulted.
	manifest := `apiVersion: v1
kind: ConfigMap
metadata:
  name: cm2
`
	result, err := (&Apply{Manifest: manifest, Namespace: otherNamespace}).Run(ctx, mockCM)
	assert.NoError(t, err)
	assert.Contains(t, result, "ConfigMap "+otherNamespace+"/cm2 applied")
}

func TestApplyValidation(t *testing.T) {
	ctx := context.Background()
	mockCM := testmocks.NewMockClusterManager()

	_, err := (&Apply{Manifest: "   "}).Run(ctx, mockCM)
	assert.Error(t, err)

	_, err = (&Apply{Manifest: "---\n---\n"}).Run(ctx, mockCM)
	assert.Error(t, err)
}

func TestDecodeManifests(t *testing.T) {
	objs, err := decodeManifests(applyManifest)
	assert.NoError(t, err)
	assert.Len(t, objs, 2)

	_, err = decodeManifests("foo: bar")
	assert.Error(t, err) // missing apiVersion/kind

	_, err = decodeManifests(`apiVersion: v1
kind: ConfigMap
`)
	assert.Error(t, err) // missing metadata.name
}

// The fake client drops patch options, so this checks the request itself.
func TestApplySendsServerSideApply(t *testing.T) {
	var got *http.Request
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"cm1"}}`))
	}))
	defer srv.Close()
	dyn, err := dynamic.NewForConfig(&rest.Config{Host: srv.URL})
	require.NoError(t, err)

	fakeClient := fake.NewSimpleClientset()
	fakeClient.Resources = applyDiscovery()
	mockCM := testmocks.NewMockClusterManager()
	mockCM.On("GetCurrentRESTMapper").Return(testmocks.NewRESTMapper(fakeClient.Discovery()), nil)
	mockCM.On("GetCurrentDynamicClient").Return(dyn, nil)
	mockCM.On("GetCurrentNamespace").Return(defaultNamespace)

	manifest := `apiVersion: v1
kind: ConfigMap
metadata:
  name: cm1
  managedFields: [{manager: kubectl}]
`
	for force, want := range map[bool]string{false: "false", true: "true"} {
		_, err := (&Apply{Manifest: manifest, Force: force}).Run(t.Context(), mockCM)
		require.NoError(t, err)
		assert.Equal(t, http.MethodPatch, got.Method)
		assert.Contains(t, got.Header.Get("Content-Type"), "application/apply-patch+")
		assert.Equal(t, "kai", got.URL.Query().Get("fieldManager"))
		assert.Equal(t, want, got.URL.Query().Get("force"))
		assert.NotContains(t, string(body), "managedFields")
	}
}

func TestApplyReportsPartialFailure(t *testing.T) {
	fakeClient := fake.NewSimpleClientset()
	fakeClient.Resources = applyDiscovery()
	dyn := testmocks.NewDynamicClient(applyListKinds)
	dyn.PrependReactor("patch", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: "namespaces"}, "team-a", errors.New("field owned by helm"))
	})

	mockCM := testmocks.NewMockClusterManager()
	mockCM.On("GetCurrentRESTMapper").Return(testmocks.NewRESTMapper(fakeClient.Discovery()), nil)
	mockCM.On("GetCurrentDynamicClient").Return(dyn, nil)
	mockCM.On("GetCurrentNamespace").Return(defaultNamespace)

	_, err := (&Apply{Manifest: applyManifest}).Run(t.Context(), mockCM)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Applied 1 of 2 object(s)")
	assert.Contains(t, err.Error(), "ConfigMap default/cm1 applied")
	assert.Contains(t, err.Error(), "FAILED: failed to apply Namespace team-a")
	assert.Contains(t, err.Error(), "set force")
	assert.True(t, apierrors.IsConflict(err))
}

func TestCurrentRESTMapper(t *testing.T) {
	cm := New()
	_, err := cm.GetCurrentRESTMapper()
	require.ErrorContains(t, err, "switch_context")

	srv, _ := newCountingAPIServer(t)
	require.NoError(t, cm.LoadKubeConfig(t.Context(), "local", writeKubeconfig(t, "good", srv.URL)))
	mapper, err := cm.GetCurrentRESTMapper()
	require.NoError(t, err)
	assert.NotNil(t, mapper)
}

func TestManifestFailuresNameTheObject(t *testing.T) {
	dyn := testmocks.NewDynamicClient(applyListKinds)
	for _, verb := range []string{"patch", "delete"} {
		dyn.PrependReactor(verb, "configmaps", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "configmaps"}, "cm1", errors.New("no"))
		})
	}
	disc := fake.NewClientset()
	disc.Resources = applyDiscovery()
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentNamespace").Return(defaultNamespace).Maybe()
	cm.On("GetCurrentDynamicClient").Return(dyn, nil)
	cm.On("GetCurrentRESTMapper").Return(testmocks.NewRESTMapper(disc.Discovery()), nil)

	const manifest = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: cm1, namespace: default}\n---\n" +
		"apiVersion: example.com/v1\nkind: Unknown\nmetadata: {name: u1}\n"

	_, err := (&Apply{Manifest: manifest}).Run(t.Context(), cm)
	require.ErrorContains(t, err, "Applied 0 of 2")
	require.ErrorContains(t, err, "failed to apply ConfigMap default/cm1")
	require.ErrorContains(t, err, "unable to resolve example.com/v1/Unknown")
	assert.True(t, apierrors.IsForbidden(err), "the cause stays reachable")

	_, err = (&Delete{Manifest: manifest}).Run(t.Context(), cm)
	require.ErrorContains(t, err, "Deleted 0 of 2")
	require.ErrorContains(t, err, "failed to delete ConfigMap default/cm1")
}
