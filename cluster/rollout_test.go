package cluster

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// replicaSetFor returns the ReplicaSet the deployment controller keeps for a revision.
func replicaSetFor(d *appsv1.Deployment, revision int, image string) *appsv1.ReplicaSet {
	template := *d.Spec.Template.DeepCopy()
	template.Spec.Containers[0].Image = image
	template.Labels[appsv1.DefaultDeploymentUniqueLabelKey] = "hash" + strconv.Itoa(revision)
	return &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:            d.Name + "-" + strconv.Itoa(revision),
			Namespace:       d.Namespace,
			Labels:          template.Labels,
			Annotations:     map[string]string{revisionAnnotation: strconv.Itoa(revision), changeCauseAnnotation: "use " + image},
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(d, appsv1.SchemeGroupVersion.WithKind("Deployment"))},
		},
		Spec: appsv1.ReplicaSetSpec{Template: template},
	}
}

func TestRolloutUndoRestoresTemplate(t *testing.T) {
	labels := map[string]string{"app": "web"}
	web := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: testNamespace, UID: types.UID("web-uid")},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "web", Image: "web:10"}}},
			},
		},
	}
	stranger := replicaSetFor(web, 9, "stranger:1")
	stranger.Name, stranger.OwnerReferences = "stranger", nil
	paused := web.DeepCopy()
	paused.Spec.Paused = true

	for name, tc := range map[string]struct {
		deployment *appsv1.Deployment
		revision   int64
		image      string
		err        string
	}{
		"previous revision":  {web, 0, "web:3", ""},
		"specific revision":  {web, 2, "web:2", ""},
		"unknown revision":   {web, 7, "web:10", "revision 7 of deployment \"web\" not found"},
		"foreign ReplicaSet": {web, 9, "web:10", "revision 9 of deployment \"web\" not found"},
		"current revision":   {web, 10, "web:10", "already matches revision 10"},
		"paused":             {paused, 0, "web:10", "paused"},
	} {
		t.Run(name, func(t *testing.T) {
			cm, client := managerWith(tc.deployment.DeepCopy(), stranger.DeepCopy(),
				replicaSetFor(web, 2, "web:2"), replicaSetFor(web, 3, "web:3"), replicaSetFor(web, 10, "web:10"))

			_, err := (&Deployment{Name: "web", Namespace: testNamespace}).RolloutUndo(t.Context(), cm, tc.revision)
			got, getErr := client.AppsV1().Deployments(testNamespace).Get(t.Context(), "web", metav1.GetOptions{})
			require.NoError(t, getErr)
			assert.Equal(t, tc.image, got.Spec.Template.Spec.Containers[0].Image)
			assert.Equal(t, labels, got.Spec.Template.Labels, "the controller owns the hash label")

			if tc.err != "" {
				assert.ErrorContains(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "use "+tc.image, got.Annotations[changeCauseAnnotation])
		})
	}

	t.Run("no earlier revision", func(t *testing.T) {
		cm, _ := managerWith(web.DeepCopy(), replicaSetFor(web, 1, "web:10"))
		_, err := (&Deployment{Name: "web", Namespace: testNamespace}).RolloutUndo(t.Context(), cm, 0)
		assert.ErrorContains(t, err, "no earlier revision")
	})
}
