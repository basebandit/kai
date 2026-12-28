package cluster

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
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
