package cluster

import (
	"errors"
	"testing"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestDeleteByLabelNamesWhatItCouldNotDelete(t *testing.T) {
	labels := map[string]interface{}{"app": "web"}
	meta := func(namespace, name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: map[string]string{"app": "web"}}
	}

	for resource, tc := range map[string]struct {
		objects []runtime.Object
		remove  func(cm kai.ClusterManager) (string, error)
	}{
		"services": {
			objects: []runtime.Object{
				&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "shop"}},
				&corev1.Service{ObjectMeta: meta("shop", "one")}, &corev1.Service{ObjectMeta: meta("shop", "two")},
			},
			remove: func(cm kai.ClusterManager) (string, error) {
				return (&Service{Namespace: "shop", Labels: labels}).Delete(t.Context(), cm)
			},
		},
		"namespaces": {
			objects: []runtime.Object{&corev1.Namespace{ObjectMeta: meta("", "one")}, &corev1.Namespace{ObjectMeta: meta("", "two")}},
			remove: func(cm kai.ClusterManager) (string, error) {
				return (&Namespace{Labels: labels}).Delete(t.Context(), cm)
			},
		},
	} {
		t.Run(resource, func(t *testing.T) {
			client := fake.NewClientset(tc.objects...)
			refused := errors.New("refused by a webhook")
			client.PrependReactor("delete", resource, func(action k8stesting.Action) (bool, runtime.Object, error) {
				if action.(k8stesting.DeleteAction).GetName() == "two" {
					return true, nil, refused
				}
				return false, nil, nil
			})
			cm := testmocks.NewMockClusterManager()
			cm.On("GetCurrentClient").Return(client, nil)

			_, err := tc.remove(cm)
			require.ErrorIs(t, err, refused)
			assert.ErrorContains(t, err, "Deleted 1 of 2 "+resource)
			assert.ErrorContains(t, err, "- one")
			assert.ErrorContains(t, err, "two: refused by a webhook")
		})
	}
}
