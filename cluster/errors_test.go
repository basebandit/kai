package cluster

import (
	"errors"
	"testing"

	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestIsTransient(t *testing.T) {
	pods := schema.GroupResource{Resource: "pods"}
	assert.True(t, isTransient(apierrors.NewServiceUnavailable("starting")))
	assert.True(t, isTransient(apierrors.NewTooManyRequests("slow down", 1)))
	assert.False(t, isTransient(apierrors.NewNotFound(pods, "x")))
	assert.False(t, isTransient(apierrors.NewForbidden(pods, "x", errors.New("no"))))
	assert.False(t, isTransient(t.Context().Err()))
}

func TestCheckNamespace(t *testing.T) {
	client := fake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace}})
	assert.NoError(t, checkNamespace(t.Context(), client, testNamespace))
	assert.ErrorContains(t, checkNamespace(t.Context(), client, nonexistentNS), "not found")

	respond := errors.New("dial tcp: no route to host")
	client.PrependReactor("get", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, respond
	})
	err := checkNamespace(t.Context(), client, testNamespace)
	assert.ErrorIs(t, err, respond)
	assert.NotContains(t, err.Error(), "not found")

	respond = apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, testNamespace, errors.New("scoped account"))
	assert.NoError(t, checkNamespace(t.Context(), client, testNamespace))
}

func TestUpdatesRetryOnConflict(t *testing.T) {
	replicas := int32(1)
	meta := metav1.ObjectMeta{Name: "x", Namespace: testNamespace}
	for name, update := range map[string]func(cm *testmocks.MockClusterManager) (string, error){
		"configmaps": func(cm *testmocks.MockClusterManager) (string, error) {
			return (&ConfigMap{Name: "x", Namespace: testNamespace, Data: map[string]interface{}{"k": "v"}}).Update(t.Context(), cm)
		},
		"secrets": func(cm *testmocks.MockClusterManager) (string, error) {
			return (&Secret{Name: "x", Namespace: testNamespace, Data: map[string]interface{}{"k": "v"}}).Update(t.Context(), cm)
		},
		"deployments": func(cm *testmocks.MockClusterManager) (string, error) {
			return (&Deployment{Name: "x", Namespace: testNamespace, Replicas: 3}).Scale(t.Context(), cm)
		},
		"nodes": func(cm *testmocks.MockClusterManager) (string, error) {
			return (&Node{Name: "x"}).Cordon(t.Context(), cm)
		},
	} {
		t.Run(name, func(t *testing.T) {
			client := fake.NewClientset(
				&corev1.ConfigMap{ObjectMeta: meta},
				&corev1.Secret{ObjectMeta: meta},
				&appsv1.Deployment{ObjectMeta: meta, Spec: appsv1.DeploymentSpec{Replicas: &replicas}},
				&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "x"}},
			)
			attempts := 0
			client.PrependReactor("update", name, func(k8stesting.Action) (bool, runtime.Object, error) {
				attempts++
				if attempts > 1 {
					return false, nil, nil
				}
				return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: name}, "x", errors.New("object modified"))
			})
			cm := testmocks.NewMockClusterManager()
			cm.On("GetCurrentClient").Return(client, nil)

			_, err := update(cm)
			assert.NoError(t, err)
			assert.Equal(t, 2, attempts)
		})
	}
}
