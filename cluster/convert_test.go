package cluster

import (
	"testing"

	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
)

func TestToString(t *testing.T) {
	for want, value := range map[string]interface{}{
		"":              nil,
		"text":          "text",
		"8080":          float64(8080),
		"1000000":       float64(1000000), // fmt prints 1e+06
		"0.5":           0.5,
		"true":          true,
		`{"a":[1,"b"]}`: map[string]interface{}{"a": []interface{}{float64(1), "b"}},
	} {
		assert.Equal(t, want, toString(value))
	}
}

// Numbers are what a tool call holds when an assistant leaves out the quotes.
func TestCreateKeepsValuesThatAreNotStrings(t *testing.T) {
	env := map[string]interface{}{"PORT": float64(8080), "MODE": "fast"}
	wantEnv := []corev1.EnvVar{{Name: "MODE", Value: "fast"}, {Name: "PORT", Value: "8080"}}
	wantPorts := []corev1.ContainerPort{{ContainerPort: 53, Protocol: corev1.ProtocolUDP}}

	t.Run("deployment", func(t *testing.T) {
		client := testmocks.NewDynamicClient(nil)
		cm := testmocks.NewMockClusterManager()
		cm.On("GetCurrentDynamicClient").Return(client, nil)

		_, err := (&Deployment{
			Name: "web", Namespace: testNamespace, Image: "nginx", Replicas: 2, Env: env, ContainerPort: "53/udp",
		}).Create(t.Context(), cm)
		require.NoError(t, err)

		object, err := client.Resource(appsv1.SchemeGroupVersion.WithResource("deployments")).
			Namespace(testNamespace).Get(t.Context(), "web", metav1.GetOptions{})
		require.NoError(t, err)
		var got appsv1.Deployment
		require.NoError(t, runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, &got))
		assert.Equal(t, int32(2), *got.Spec.Replicas)
		assert.Equal(t, map[string]string{"app": "web"}, got.Spec.Selector.MatchLabels)
		assert.Equal(t, wantEnv, got.Spec.Template.Spec.Containers[0].Env)
		assert.Equal(t, wantPorts, got.Spec.Template.Spec.Containers[0].Ports)
	})

	t.Run("pod", func(t *testing.T) {
		client := fake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace}})
		cm := testmocks.NewMockClusterManager()
		cm.On("GetCurrentClient").Return(client, nil)

		_, err := (&Pod{
			Name: "web", Namespace: testNamespace, Image: "nginx", Env: env, ContainerPort: "53/udp",
			Command:      []interface{}{"sleep", float64(3600)},
			NodeSelector: map[string]interface{}{"zone": float64(1)},
		}).Create(t.Context(), cm)
		require.NoError(t, err)

		got, err := client.CoreV1().Pods(testNamespace).Get(t.Context(), "web", metav1.GetOptions{})
		require.NoError(t, err)
		container := got.Spec.Containers[0]
		assert.Equal(t, wantEnv, container.Env)
		assert.Equal(t, wantPorts, container.Ports)
		assert.Equal(t, []string{"sleep", "3600"}, container.Command)
		assert.Equal(t, map[string]string{"zone": "1"}, got.Spec.NodeSelector)
	})
}
