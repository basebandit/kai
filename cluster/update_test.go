package cluster

import (
	"errors"
	"testing"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func managerWith(objects ...runtime.Object) (*testmocks.MockClusterManager, *fake.Clientset) {
	client := fake.NewClientset(objects...)
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentClient").Return(client, nil)
	cm.On("GetCurrentNamespace").Return(testNamespace).Maybe()
	return cm, client
}

func TestDeploymentUpdateContainer(t *testing.T) {
	meta := metav1.ObjectMeta{Name: "web", Namespace: testNamespace}
	existing := &appsv1.Deployment{ObjectMeta: meta, Spec: appsv1.DeploymentSpec{
		Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
		Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{
			Name:  "web",
			Env:   []corev1.EnvVar{{Name: "A", Value: "old"}},
			Ports: []corev1.ContainerPort{{ContainerPort: 80}},
		}}}},
	}}

	cm, client := managerWith(existing)
	_, err := (&Deployment{
		Name:            "web",
		Env:             map[string]interface{}{"A": "new", "B": "added", "C": 3},
		ContainerPort:   "53/udp",
		ImagePullPolicy: "Sometimes",
		Labels:          map[string]interface{}{"app": "other", "tier": 1},
	}).Update(t.Context(), cm)
	require.NoError(t, err)

	got, err := client.AppsV1().Deployments(testNamespace).Get(t.Context(), "web", metav1.GetOptions{})
	require.NoError(t, err)
	container := got.Spec.Template.Spec.Containers[0]
	assert.Equal(t, []corev1.EnvVar{{Name: "A", Value: "new"}, {Name: "B", Value: "added"}, {Name: "C", Value: "3"}}, container.Env)
	assert.Equal(t, []corev1.ContainerPort{{ContainerPort: 80}, {ContainerPort: 53, Protocol: corev1.ProtocolUDP}}, container.Ports)
	assert.Empty(t, container.ImagePullPolicy, "an unknown policy is ignored")
	assert.Equal(t, map[string]string{"app": "other", "tier": "1"}, got.Spec.Template.Labels)
	assert.Equal(t, map[string]string{"app": "web"}, got.Spec.Selector.MatchLabels, "the API server refuses selector changes")

	for field, d := range map[string]*Deployment{
		"image":                 {Image: "nginx"},
		"environment variables": {Env: map[string]interface{}{"A": "x"}},
		"container port":        {ContainerPort: "80"},
		"image pull policy":     {ImagePullPolicy: "Always"},
	} {
		cm, _ := managerWith(&appsv1.Deployment{ObjectMeta: meta})
		d.Name = "web"
		_, err := d.Update(t.Context(), cm)
		assert.ErrorContains(t, err, "no suitable container found to update "+field)
	}
}

func TestServiceUpdateValues(t *testing.T) {
	existing := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: testNamespace},
		Spec:       corev1.ServiceSpec{ClusterIP: "10.0.0.1", Type: corev1.ServiceTypeClusterIP},
	}

	t.Run("ports", func(t *testing.T) {
		cm, client := managerWith(existing.DeepCopy())
		_, err := (&Service{Name: "web", Namespace: testNamespace, Ports: []ServicePort{
			{Port: 80},
			{Port: 81, TargetPort: int32(8081)},
			{Port: 82, TargetPort: 8082},
			{Port: 83, TargetPort: 8083.0},
			{Port: 53, TargetPort: "dns", Protocol: "udp", Name: "dns"},
		}}).Update(t.Context(), cm)
		require.NoError(t, err)

		got, err := client.CoreV1().Services(testNamespace).Get(t.Context(), "web", metav1.GetOptions{})
		require.NoError(t, err)
		assert.Equal(t, "10.0.0.1", got.Spec.ClusterIP, "unset fields stay")
		assert.Equal(t, []corev1.ServicePort{
			{Port: 80, Protocol: corev1.ProtocolTCP, TargetPort: intstr.FromInt32(80)},
			{Port: 81, Protocol: corev1.ProtocolTCP, TargetPort: intstr.FromInt32(8081)},
			{Port: 82, Protocol: corev1.ProtocolTCP, TargetPort: intstr.FromInt32(8082)},
			{Port: 83, Protocol: corev1.ProtocolTCP, TargetPort: intstr.FromInt32(8083)},
			{Name: "dns", Port: 53, Protocol: corev1.ProtocolUDP, TargetPort: intstr.FromString("dns")},
		}, got.Spec.Ports)
	})

	for want, s := range map[string]*Service{
		"invalid service type":        {Type: "Nope"},
		"invalid session affinity":    {SessionAffinity: "Nope"},
		"invalid protocol":            {Ports: []ServicePort{{Port: 80, Protocol: "icmp"}}},
		"unsupported targetPort type": {Ports: []ServicePort{{Port: 80, TargetPort: true}}},
	} {
		t.Run(want, func(t *testing.T) {
			s.Name, s.Namespace = "web", testNamespace
			cm, client := managerWith(existing.DeepCopy())
			_, err := s.Update(t.Context(), cm)
			require.ErrorContains(t, err, want)
			for _, action := range client.Actions() {
				assert.NotEqual(t, "update", action.GetVerb())
			}
		})
	}
}

func TestIngressUpdateValues(t *testing.T) {
	existing := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: testNamespace}}
	rule := func(pathType, service string) []kai.IngressRule {
		return []kai.IngressRule{{Host: "h", Paths: []kai.IngressPath{{Path: "/", PathType: pathType, ServiceName: service, ServicePort: 80}}}}
	}

	cm, client := managerWith(existing.DeepCopy())
	_, err := (&Ingress{
		Name: "web", Namespace: testNamespace, IngressClassName: "nginx",
		Annotations:    map[string]interface{}{"a": "b"},
		Rules:          append(rule("", "web"), rule("Exact", "web")...),
		DefaultBackend: &kai.IngressBackend{ServiceName: "fallback", ServicePort: "http"},
	}).Update(t.Context(), cm)
	require.NoError(t, err)

	got, err := client.NetworkingV1().Ingresses(testNamespace).Get(t.Context(), "web", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, "nginx", *got.Spec.IngressClassName)
	assert.Equal(t, map[string]string{"a": "b"}, got.Annotations)
	assert.Equal(t, networkingv1.PathTypePrefix, *got.Spec.Rules[0].HTTP.Paths[0].PathType)
	assert.Equal(t, networkingv1.PathTypeExact, *got.Spec.Rules[1].HTTP.Paths[0].PathType)
	assert.Equal(t, "fallback", got.Spec.DefaultBackend.Service.Name)

	for want, i := range map[string]*Ingress{
		"invalid path type":        {Rules: rule("Nope", "web")},
		"service name is required": {Rules: rule("", "")},
		"required for backend":     {DefaultBackend: &kai.IngressBackend{}},
	} {
		i.Name, i.Namespace = "web", testNamespace
		cm, _ := managerWith(existing.DeepCopy())
		_, err := i.Update(t.Context(), cm)
		assert.ErrorContains(t, err, want)
	}
}

func TestUpdateReportsServerError(t *testing.T) {
	meta := metav1.ObjectMeta{Name: "web", Namespace: testNamespace}
	cm, client := managerWith(&appsv1.Deployment{ObjectMeta: meta}, &corev1.Service{ObjectMeta: meta})
	cause := errors.New("quota exceeded")
	client.PrependReactor("update", "*", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, cause
	})

	_, err := (&Deployment{Name: "web", Replicas: 2}).Update(t.Context(), cm)
	require.ErrorIs(t, err, cause)
	_, err = (&Service{Name: "web", Namespace: testNamespace, ClusterIP: "10.0.0.2"}).Update(t.Context(), cm)
	require.ErrorIs(t, err, cause)
}
