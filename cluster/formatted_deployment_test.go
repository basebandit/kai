package cluster

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func fullDeployment() *appsv1.Deployment {
	at := metav1.NewTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	volume := func(name string, source corev1.VolumeSource) corev1.Volume {
		return corev1.Volume{Name: name, VolumeSource: source}
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop", CreationTimestamp: at, Labels: map[string]string{"tier": "front", "app": "web"}},
		Spec: appsv1.DeploymentSpec{
			Replicas: new(int32(3)),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Strategy: appsv1.DeploymentStrategy{
				Type:          appsv1.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &appsv1.RollingUpdateDeployment{MaxUnavailable: new(intstr.FromInt32(0)), MaxSurge: new(intstr.FromString("25%"))},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name: "web", Image: "nginx:1.29", ImagePullPolicy: corev1.PullIfNotPresent,
						Ports: []corev1.ContainerPort{{ContainerPort: 80, Protocol: corev1.ProtocolTCP}},
						Env:   []corev1.EnvVar{{Name: "MODE", Value: "live"}, {Name: "KEY", ValueFrom: &corev1.EnvVarSource{}}},
						Resources: corev1.ResourceRequirements{
							Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("128Mi"), corev1.ResourceCPU: resource.MustParse("500m")},
							Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m")},
						},
					}},
					Volumes: []corev1.Volume{
						volume("data", corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "disk"}}),
						volume("conf", corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: "web-conf"}}}),
						volume("cert", corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "web-cert"}}),
						volume("tmp", corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}),
						volume("host", corev1.VolumeSource{HostPath: &corev1.HostPathVolumeSource{}}),
					},
				},
			},
		},
		Status: appsv1.DeploymentStatus{
			ReadyReplicas: 2, UpdatedReplicas: 3, AvailableReplicas: 2,
			Conditions: []appsv1.DeploymentCondition{{
				Type: appsv1.DeploymentAvailable, Status: corev1.ConditionFalse, LastUpdateTime: at, Message: "not enough pods", Reason: "MinimumReplicasUnavailable",
			}},
		},
	}
}

const podTemplateText = `
Strategy: RollingUpdate
Max Unavailable: 0
Max Surge: 25%

Containers:
1. web (Image: nginx:1.29)
   Ports:
   - 80/TCP
   Environment:
   - MODE: live
   - KEY: <set from source>
   Resources:
     Limits:
     - cpu: 500m
     - memory: 128Mi
     Requests:
     - cpu: 100m
   Image Pull Policy: IfNotPresent

Volumes:
- data
  Type: PersistentVolumeClaim (Claim: disk)
- conf
  Type: ConfigMap (Name: web-conf)
- cert
  Type: Secret (Name: web-cert)
- tmp
  Type: EmptyDir
- host
  Type: Other

Pod Labels:
- app: web
`

func TestFormatDeploymentFullText(t *testing.T) {
	assert.Equal(t, `Deployment: web
Namespace: shop
Replicas: 2/3 (available/total)
Created: 2026-01-02T03:04:05Z
Ready: 2

Conditions:
- Type: Available, Status: False, Last Update: 2026-01-02T03:04:05Z
  Message: not enough pods

Selector:
- app: web

Labels:
- app: web
- tier: front
`+podTemplateText, formatDeployment(fullDeployment()))
}

func TestFormatDeploymentDetailedFullText(t *testing.T) {
	assert.Equal(t, `Deployment: web
Namespace: shop
Replicas: 2/3 (available/total)
Created: 2026-01-02T03:04:05Z

Conditions:
- Type: Available, Status: False, Last Update: 2026-01-02T03:04:05Z
  Message: not enough pods
  Reason: MinimumReplicasUnavailable

Selector:
- app: web
`+podTemplateText+`
Status Summary:
- Ready: 2/3
- Up-to-date: 3
- Available: 2
`, formatDeploymentDetailed(fullDeployment()))
}
