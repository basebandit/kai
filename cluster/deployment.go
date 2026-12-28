package cluster

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/basebandit/kai"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
)

// Deployment represents a Kubernetes deployment configuration
type Deployment struct {
	Name             string
	Namespace        string
	Image            string
	Replicas         float64
	Labels           map[string]interface{}
	ContainerPort    string
	Env              map[string]interface{}
	ImagePullPolicy  string
	ImagePullSecrets []interface{}

	// Page selects which part of a List to return.
	Page kai.Page
}

// Create creates a new deployment in the cluster
func (d *Deployment) Create(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	slog.Debug("deployment create requested",
		slog.String("name", d.Name),
		slog.String("namespace", d.Namespace),
	)

	// Add default app label for when no labels provided
	labels := map[string]interface{}{
		"app": d.Name,
	}

	if d.Labels != nil {
		for k, v := range d.Labels {
			labels[k] = v
		}
	}

	// Container definition
	container := map[string]interface{}{
		"name":  d.Name,
		"image": d.Image,
	}

	// Process container port if specified
	if d.ContainerPort != "" {
		parts := strings.Split(d.ContainerPort, "/")
		var portVal int64
		if _, err := fmt.Sscanf(parts[0], "%d", &portVal); err == nil {
			portDefinition := map[string]interface{}{
				"containerPort": portVal,
			}

			// Add protocol if specified
			if len(parts) > 1 && (parts[1] == "TCP" || parts[1] == "UDP" || parts[1] == "SCTP") {
				portDefinition["protocol"] = parts[1]
			}

			container["ports"] = []interface{}{portDefinition}
		}
	}

	// Add environment variables if specified
	if len(d.Env) > 0 {
		envVars := make([]interface{}, 0, len(d.Env))
		for k, v := range d.Env {
			if strVal, ok := v.(string); ok {
				envVars = append(envVars, map[string]interface{}{
					"name":  k,
					"value": strVal,
				})
			}
		}
		if len(envVars) > 0 {
			container["env"] = envVars
		}
	}

	// Set image pull policy if specified
	if d.ImagePullPolicy != "" {
		validPolicies := map[string]bool{"Always": true, "IfNotPresent": true, "Never": true}
		if _, ok := validPolicies[d.ImagePullPolicy]; ok {
			container["imagePullPolicy"] = d.ImagePullPolicy
		}
	}

	podSpec := map[string]interface{}{
		"containers": []interface{}{container},
	}

	// Add image pull secrets if specified
	if len(d.ImagePullSecrets) > 0 {
		pullSecrets := make([]interface{}, 0, len(d.ImagePullSecrets))
		for _, v := range d.ImagePullSecrets {
			if strVal, ok := v.(string); ok && strVal != "" {
				pullSecrets = append(pullSecrets, map[string]interface{}{
					"name": strVal,
				})
			}
		}
		if len(pullSecrets) > 0 {
			podSpec["imagePullSecrets"] = pullSecrets
		}
	}

	// Create the deployment resource
	deployment := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata": map[string]interface{}{
				"name":      d.Name,
				"namespace": d.Namespace,
				"labels":    labels,
			},
			"spec": map[string]interface{}{
				"replicas": d.Replicas,
				"selector": map[string]interface{}{
					"matchLabels": labels,
				},
				"template": map[string]interface{}{
					"metadata": map[string]interface{}{
						"labels": labels,
					},
					"spec": podSpec,
				},
			},
		},
	}

	gvr := schema.GroupVersionResource{
		Group:    "apps",
		Version:  "v1",
		Resource: "deployments",
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	client, err := cm.GetCurrentDynamicClient()
	if err != nil {
		slog.Warn("failed to get dynamic client for deployment create",
			slog.String("name", d.Name),
			slog.String("namespace", d.Namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to get a dynamic client: %w", err)
	}

	_, err = client.Resource(gvr).Namespace(d.Namespace).Create(timeoutCtx, deployment, metav1.CreateOptions{})
	if err != nil {
		slog.Warn("failed to create deployment",
			slog.String("name", d.Name),
			slog.String("namespace", d.Namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to create deployment: %w", err)
	}

	slog.Info("deployment created",
		slog.String("name", d.Name),
		slog.String("namespace", d.Namespace),
	)

	result = fmt.Sprintf("Deployment %q created successfully in namespace %q with %g replica(s)", d.Name, d.Namespace, d.Replicas)

	return result, nil
}

// Get retrieves information about a specific deployment
func (d *Deployment) Get(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	slog.Debug("deployment get requested",
		slog.String("name", d.Name),
		slog.String("namespace", d.Namespace),
	)

	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for deployment get",
			slog.String("name", d.Name),
			slog.String("namespace", d.Namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	// If namespace is empty, use current namespace
	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	// Get the deployment
	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		slog.Warn("failed to get deployment",
			slog.String("name", d.Name),
			slog.String("namespace", namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to get deployment: %w", err)
	}

	result = formatDeployment(deployment)
	return result, nil
}

// Update updates an existing deployment in the cluster
func (d *Deployment) Update(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return d.tryUpdate(ctx, cm) })
}

func (d *Deployment) tryUpdate(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	slog.Debug("deployment update requested",
		slog.String("name", d.Name),
		slog.String("namespace", d.Namespace),
	)

	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for deployment update",
			slog.String("name", d.Name),
			slog.String("namespace", d.Namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// If namespace is empty, use current namespace
	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	// Get the current deployment
	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		slog.Warn("failed to get deployment for update",
			slog.String("name", d.Name),
			slog.String("namespace", namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to get deployment: %w", err)
	}

	if err := d.applyTo(deployment); err != nil {
		slog.Warn("cannot apply the deployment update",
			slog.String("name", d.Name),
			slog.String("namespace", namespace),
			slog.String("error", err.Error()),
		)
		return result, err
	}

	// Update the deployment
	updatedDeployment, err := client.AppsV1().Deployments(namespace).Update(timeoutCtx, deployment, metav1.UpdateOptions{})
	if err != nil {
		slog.Warn("failed to update deployment",
			slog.String("name", d.Name),
			slog.String("namespace", namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to update deployment: %w", err)
	}

	slog.Info("deployment updated",
		slog.String("name", updatedDeployment.Name),
		slog.String("namespace", updatedDeployment.Namespace),
	)

	result = fmt.Sprintf("Deployment %q updated successfully in namespace %q", updatedDeployment.Name, updatedDeployment.Namespace)
	if updatedDeployment.Spec.Replicas != nil {
		result += fmt.Sprintf(" with %d replica(s)", *updatedDeployment.Spec.Replicas)
	}

	return result, nil
}

// applyTo changes deployment to the values set in d.
func (d *Deployment) applyTo(deployment *appsv1.Deployment) error {
	if d.Replicas > 0 {
		replicas := int32(d.Replicas)
		deployment.Spec.Replicas = &replicas
	}
	if err := d.applyToContainer(deployment.Spec.Template.Spec.Containers); err != nil {
		return err
	}
	if d.Labels != nil {
		d.applyLabels(deployment)
	}

	var pullSecrets []corev1.LocalObjectReference
	for _, v := range d.ImagePullSecrets {
		if name, ok := v.(string); ok && name != "" {
			pullSecrets = append(pullSecrets, corev1.LocalObjectReference{Name: name})
		}
	}
	if len(pullSecrets) > 0 {
		deployment.Spec.Template.Spec.ImagePullSecrets = pullSecrets
	}
	return nil
}

// applyLabels sets the labels on the deployment and its pods. The selector stays,
// because the API server refuses to change it.
func (d *Deployment) applyLabels(deployment *appsv1.Deployment) {
	labels := convertToStringMap(d.Labels)
	mergeLabels(&deployment.Labels, labels)
	mergeLabels(&deployment.Spec.Template.Labels, labels)
}

// applyToContainer updates the first container.
func (d *Deployment) applyToContainer(containers []corev1.Container) error {
	var field string
	switch {
	case d.Image != "":
		field = "image"
	case len(d.Env) > 0:
		field = "environment variables"
	case d.ContainerPort != "":
		field = "container port"
	case d.ImagePullPolicy != "":
		field = "image pull policy"
	default:
		return nil
	}
	if len(containers) == 0 {
		return fmt.Errorf("no suitable container found to update %s", field)
	}

	container := &containers[0]
	if d.Image != "" {
		container.Image = d.Image
	}
	setContainerEnv(container, d.Env)
	setContainerPort(container, d.ContainerPort)
	switch policy := corev1.PullPolicy(d.ImagePullPolicy); policy {
	case corev1.PullAlways, corev1.PullIfNotPresent, corev1.PullNever:
		container.ImagePullPolicy = policy
	}
	return nil
}

// setContainerEnv replaces variables that exist and adds the others.
func setContainerEnv(container *corev1.Container, env map[string]interface{}) {
	for _, name := range slices.Sorted(maps.Keys(env)) {
		value, ok := env[name].(string)
		if !ok {
			continue
		}
		variable := corev1.EnvVar{Name: name, Value: value}
		i := slices.IndexFunc(container.Env, func(e corev1.EnvVar) bool { return e.Name == name })
		if i >= 0 {
			container.Env[i] = variable
		} else {
			container.Env = append(container.Env, variable)
		}
	}
}

// setContainerPort sets a port given as "8080" or "8080/UDP".
func setContainerPort(container *corev1.Container, spec string) {
	number, protocol, hasProtocol := strings.Cut(spec, "/")
	var port corev1.ContainerPort
	if _, err := fmt.Sscanf(number, "%d", &port.ContainerPort); err != nil {
		return
	}
	if !hasProtocol {
		port.Protocol = corev1.ProtocolTCP
	} else if p, ok := parseProtocol(protocol); ok {
		port.Protocol = p
	}

	i := slices.IndexFunc(container.Ports, func(p corev1.ContainerPort) bool { return p.ContainerPort == port.ContainerPort })
	if i >= 0 {
		container.Ports[i] = port
	} else {
		container.Ports = append(container.Ports, port)
	}
}

func parseProtocol(name string) (corev1.Protocol, bool) {
	switch p := corev1.Protocol(strings.ToUpper(name)); p {
	case corev1.ProtocolTCP, corev1.ProtocolUDP, corev1.ProtocolSCTP:
		return p, true
	default:
		return "", false
	}
}

// mergeLabels copies src into dst, creating dst when it is nil.
func mergeLabels(dst *map[string]string, src map[string]string) {
	if *dst == nil {
		*dst = make(map[string]string, len(src))
	}
	maps.Copy(*dst, src)
}

// List lists deployments in the specified namespace or across all namespaces
func (d *Deployment) List(ctx context.Context, cm kai.ClusterManager, allNamespaces bool, labelSelector string) (string, error) {
	var result string

	slog.Debug("deployment list requested",
		slog.Bool("all_namespaces", allNamespaces),
		slog.String("namespace", d.Namespace),
		slog.String("label_selector", labelSelector),
	)

	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for deployment list",
			slog.Bool("all_namespaces", allNamespaces),
			slog.String("namespace", d.Namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("error getting client: %w", err)
	}

	listOptions := pageOptions(d.Page, metav1.ListOptions{
		LabelSelector: labelSelector,
	})

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	// If namespace is empty but allNamespaces is false, use the current namespace
	namespace := d.Namespace
	if namespace == "" && !allNamespaces {
		namespace = cm.GetCurrentNamespace()
	}

	if allNamespaces {
		deployments, err := client.AppsV1().Deployments("").List(timeoutCtx, listOptions)
		if err != nil {
			slog.Warn("failed to list deployments across all namespaces",
				slog.String("label_selector", labelSelector),
				slog.String("error", err.Error()),
			)
			return result, fmt.Errorf("failed to list deployments: %w", err)
		}

		if len(deployments.Items) == 0 {
			result = "No deployments found across all namespaces"
			return result, nil
		}
		result = "Deployments across all namespaces:\n"
		result += formatDeploymentList(deployments) + moreResults(deployments)
	} else {
		deployments, err := client.AppsV1().Deployments(namespace).List(timeoutCtx, listOptions)
		if err != nil {
			slog.Warn("failed to list deployments in namespace",
				slog.String("namespace", namespace),
				slog.String("label_selector", labelSelector),
				slog.String("error", err.Error()),
			)
			return result, fmt.Errorf("failed to list deployments: %w", err)
		}

		if len(deployments.Items) == 0 {
			result = fmt.Sprintf("No deployments found in namespace %q.", namespace)
			return result, nil
		}

		result = fmt.Sprintf("Deployments in namespace %q:\n", namespace)
		result += formatDeploymentList(deployments) + moreResults(deployments)
	}

	return result, nil
}

// Describe provides detailed information about a deployment
func (d *Deployment) Describe(ctx context.Context, cm kai.ClusterManager) (string, error) {
	slog.Debug("deployment describe requested",
		slog.String("name", d.Name),
		slog.String("namespace", d.Namespace),
	)
	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for deployment describe",
			slog.String("name", d.Name),
			slog.String("namespace", d.Namespace),
			slog.String("error", err.Error()),
		)
		return "", fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		slog.Warn("failed to describe deployment",
			slog.String("name", d.Name),
			slog.String("namespace", namespace),
			slog.String("error", err.Error()),
		)
		return "", fmt.Errorf("failed to get deployment: %w", err)
	}

	result := formatDeploymentDetailed(deployment)
	return result, nil
}

// Delete removes a deployment from the cluster
func (d *Deployment) Delete(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	err = client.AppsV1().Deployments(namespace).Delete(timeoutCtx, d.Name, metav1.DeleteOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to delete deployment: %w", err)
	}

	result = fmt.Sprintf("Deployment %q deleted successfully from namespace %q", d.Name, namespace)
	return result, nil
}

// Scale adjusts the number of replicas for a deployment
func (d *Deployment) Scale(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return d.tryScale(ctx, cm) })
}

func (d *Deployment) tryScale(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get deployment: %w", err)
	}

	replicas := int32(d.Replicas)
	deployment.Spec.Replicas = &replicas

	_, err = client.AppsV1().Deployments(namespace).Update(timeoutCtx, deployment, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to scale deployment: %w", err)
	}

	result = fmt.Sprintf("Deployment %q scaled to %d replica(s) in namespace %q", d.Name, replicas, namespace)
	return result, nil
}

// RolloutStatus checks the status of a deployment rollout
func (d *Deployment) RolloutStatus(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get deployment: %w", err)
	}

	result = fmt.Sprintf("Deployment %q rollout status:\n", d.Name)
	result += fmt.Sprintf("  Replicas: %d desired | %d updated | %d total | %d available | %d unavailable\n",
		*deployment.Spec.Replicas,
		deployment.Status.UpdatedReplicas,
		deployment.Status.Replicas,
		deployment.Status.AvailableReplicas,
		deployment.Status.UnavailableReplicas)

	for _, condition := range deployment.Status.Conditions {
		result += fmt.Sprintf("  %s: %s (Reason: %s) - %s\n",
			condition.Type,
			condition.Status,
			condition.Reason,
			condition.Message)
	}

	if deployment.Status.Replicas == deployment.Status.UpdatedReplicas &&
		deployment.Status.UpdatedReplicas == deployment.Status.AvailableReplicas &&
		deployment.Status.ObservedGeneration >= deployment.Generation {
		result += "\nRollout complete!"
	} else {
		result += "\nRollout in progress..."
	}

	return result, nil
}

// RolloutHistory shows the revision history of a deployment
func (d *Deployment) RolloutHistory(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := observedDeployment(timeoutCtx, client, namespace, d.Name)
	if err != nil {
		return result, err
	}

	replicaSets, err := client.AppsV1().ReplicaSets(namespace).List(timeoutCtx, metav1.ListOptions{
		LabelSelector: metav1.FormatLabelSelector(deployment.Spec.Selector),
	})
	if err != nil {
		return result, fmt.Errorf("failed to list replica sets: %w", err)
	}

	result = fmt.Sprintf("Rollout history for deployment %q:\n\n", d.Name)
	result += "REVISION  CHANGE-CAUSE\n"

	for _, rs := range replicaSets.Items {
		if revision, ok := rs.Annotations[revisionAnnotation]; ok {
			changeCause := rs.Annotations[changeCauseAnnotation]
			if changeCause == "" {
				changeCause = "<none>"
			}
			result += fmt.Sprintf("%s         %s\n", revision, changeCause)
		}
	}

	return result, nil
}

const (
	revisionAnnotation    = "deployment.kubernetes.io/revision"
	changeCauseAnnotation = "kubernetes.io/change-cause"
)

// RolloutUndo rolls back a deployment to a previous revision
func (d *Deployment) RolloutUndo(ctx context.Context, cm kai.ClusterManager, revision int64) (string, error) {
	return retryOnConflict(func() (string, error) { return d.tryRolloutUndo(ctx, cm, revision) })
}

func (d *Deployment) tryRolloutUndo(ctx context.Context, cm kai.ClusterManager, revision int64) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := observedDeployment(timeoutCtx, client, namespace, d.Name)
	if err != nil {
		return result, err
	}

	if deployment.Spec.Paused {
		return result, fmt.Errorf("deployment %q is paused, resume it before rolling back", d.Name)
	}

	target, err := findRevision(timeoutCtx, client, deployment, revision)
	if err != nil {
		return result, err
	}

	template := target.Spec.Template.DeepCopy()
	delete(template.Labels, appsv1.DefaultDeploymentUniqueLabelKey)
	if equality.Semantic.DeepEqual(*template, deployment.Spec.Template) {
		return result, fmt.Errorf("deployment %q already matches revision %s", d.Name, target.Annotations[revisionAnnotation])
	}
	deployment.Spec.Template = *template

	if cause := target.Annotations[changeCauseAnnotation]; cause != "" {
		metav1.SetMetaDataAnnotation(&deployment.ObjectMeta, changeCauseAnnotation, cause)
	} else {
		delete(deployment.Annotations, changeCauseAnnotation)
	}

	_, err = client.AppsV1().Deployments(namespace).Update(timeoutCtx, deployment, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to rollback deployment: %w", err)
	}

	if revision > 0 {
		result = fmt.Sprintf("Deployment %q rolled back to revision %d in namespace %q", d.Name, revision, namespace)
	} else {
		result = fmt.Sprintf("Deployment %q rolled back to previous revision in namespace %q", d.Name, namespace)
	}

	return result, nil
}

// observedDeployment returns the deployment once its controller has processed the
// latest change. Until then the newest revision is missing from the ReplicaSets.
func observedDeployment(ctx context.Context, client kubernetes.Interface, namespace, name string) (*appsv1.Deployment, error) {
	var deployment *appsv1.Deployment
	err := wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
		var err error
		deployment, err = client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, fmt.Errorf("failed to get deployment: %w", err)
		}
		return deployment.Status.ObservedGeneration >= deployment.Generation, nil
	})
	if deployment != nil && wait.Interrupted(err) {
		return nil, fmt.Errorf("kubernetes has not processed the latest change to deployment %q yet, try again: %w", name, err)
	}
	if err != nil {
		return nil, err
	}
	return deployment, nil
}

// findRevision returns the ReplicaSet that holds a revision of the deployment.
// Revision 0 means the one before the latest.
func findRevision(ctx context.Context, client kubernetes.Interface, deployment *appsv1.Deployment, revision int64) (*appsv1.ReplicaSet, error) {
	replicaSets, err := client.AppsV1().ReplicaSets(deployment.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: metav1.FormatLabelSelector(deployment.Spec.Selector),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list replica sets: %w", err)
	}

	revisions := make(map[int64]*appsv1.ReplicaSet)
	for i := range replicaSets.Items {
		rs := &replicaSets.Items[i]
		number, err := strconv.ParseInt(rs.Annotations[revisionAnnotation], 10, 64)
		if err == nil && metav1.IsControlledBy(rs, deployment) {
			revisions[number] = rs
		}
	}

	if revision == 0 {
		numbers := slices.Sorted(maps.Keys(revisions))
		if len(numbers) < 2 {
			return nil, fmt.Errorf("deployment %q has no earlier revision to roll back to", deployment.Name)
		}
		revision = numbers[len(numbers)-2]
	}
	target, ok := revisions[revision]
	if !ok {
		return nil, fmt.Errorf("revision %d of deployment %q not found", revision, deployment.Name)
	}
	return target, nil
}

// RolloutRestart restarts a deployment
func (d *Deployment) RolloutRestart(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return d.tryRolloutRestart(ctx, cm) })
}

func (d *Deployment) tryRolloutRestart(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get deployment: %w", err)
	}

	if deployment.Spec.Template.Annotations == nil {
		deployment.Spec.Template.Annotations = make(map[string]string)
	}
	deployment.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"] = time.Now().Format(time.RFC3339)

	_, err = client.AppsV1().Deployments(namespace).Update(timeoutCtx, deployment, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to restart deployment: %w", err)
	}

	result = fmt.Sprintf("Deployment %q restarted in namespace %q", d.Name, namespace)
	return result, nil
}

// RolloutPause pauses a deployment rollout
func (d *Deployment) RolloutPause(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return d.tryRolloutPause(ctx, cm) })
}

func (d *Deployment) tryRolloutPause(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get deployment: %w", err)
	}

	deployment.Spec.Paused = true

	_, err = client.AppsV1().Deployments(namespace).Update(timeoutCtx, deployment, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to pause deployment: %w", err)
	}

	result = fmt.Sprintf("Deployment %q paused in namespace %q", d.Name, namespace)
	return result, nil
}

// RolloutResume resumes a paused deployment rollout
func (d *Deployment) RolloutResume(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return d.tryRolloutResume(ctx, cm) })
}

func (d *Deployment) tryRolloutResume(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	namespace := d.Namespace
	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	deployment, err := client.AppsV1().Deployments(namespace).Get(timeoutCtx, d.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get deployment: %w", err)
	}

	deployment.Spec.Paused = false

	_, err = client.AppsV1().Deployments(namespace).Update(timeoutCtx, deployment, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to resume deployment: %w", err)
	}

	result = fmt.Sprintf("Deployment %q resumed in namespace %q", d.Name, namespace)
	return result, nil
}
