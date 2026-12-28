package cluster

import (
	"context"
	"testing"
	"time"

	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// updatedDeployment returns a cluster whose deployment was just updated to v3.
// The deployment controller records revision 3 before the third read.
func updatedDeployment(t *testing.T) (*testmocks.MockClusterManager, *fake.Clientset) {
	t.Helper()
	labels := map[string]string{"app": deploymentName1}
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: deploymentName1, Namespace: testNamespace, Generation: 3},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "web", Image: "nginx:v3"}}},
			},
		},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 2},
	}
	client := fake.NewSimpleClientset(deployment,
		replicaSetFor(deployment, 1, "nginx:v1"), replicaSetFor(deployment, 2, "nginx:v2"))

	reads := 0
	client.PrependReactor("get", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
		if reads++; reads == 3 {
			observed := deployment.DeepCopy()
			observed.Status.ObservedGeneration = 3
			require.NoError(t, client.Tracker().Update(appsv1.SchemeGroupVersion.WithResource("deployments"), observed, testNamespace))
			require.NoError(t, client.Tracker().Add(replicaSetFor(deployment, 3, "nginx:v3")))
		}
		return false, nil, nil
	})

	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentClient").Return(client, nil)
	return cm, client
}

func TestRolloutUndoWaitsForLatestRevision(t *testing.T) {
	cm, client := updatedDeployment(t)

	_, err := (&Deployment{Name: deploymentName1, Namespace: testNamespace}).RolloutUndo(t.Context(), cm, 0)
	require.NoError(t, err)

	got, err := client.AppsV1().Deployments(testNamespace).Get(t.Context(), deploymentName1, metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, "nginx:v2", got.Spec.Template.Spec.Containers[0].Image)
}

func TestRolloutHistoryWaitsForLatestRevision(t *testing.T) {
	cm, _ := updatedDeployment(t)

	out, err := (&Deployment{Name: deploymentName1, Namespace: testNamespace}).RolloutHistory(t.Context(), cm)
	require.NoError(t, err)
	assert.Contains(t, out, "\n3 ")
}

func TestRolloutUndoReportsUnprocessedChange(t *testing.T) {
	deployment := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: deploymentName1, Namespace: testNamespace, Generation: 2}}
	client := fake.NewSimpleClientset(deployment)
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentClient").Return(client, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()

	_, err := (&Deployment{Name: deploymentName1, Namespace: testNamespace}).RolloutUndo(ctx, cm, 0)
	require.ErrorContains(t, err, "has not processed the latest change")
	for _, action := range client.Actions() {
		assert.Equal(t, "get", action.GetVerb())
	}
}

func TestRolloutOfMissingDeployment(t *testing.T) {
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentClient").Return(fake.NewSimpleClientset(), nil)
	missing := &Deployment{Name: "missing", Namespace: testNamespace}

	_, err := missing.RolloutUndo(t.Context(), cm, 0)
	require.ErrorContains(t, err, "failed to get deployment")
	_, err = missing.RolloutHistory(t.Context(), cm)
	require.ErrorContains(t, err, "failed to get deployment")
}
