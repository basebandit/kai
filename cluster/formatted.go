package cluster

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const none = "<none>"

// formatMap lists the entries under a title, sorted because Go visits a map in
// random order. An empty map prints nothing.
func formatMap(title string, m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "\n%s:\n", title)
	for _, k := range slices.Sorted(maps.Keys(m)) {
		fmt.Fprintf(&sb, "- %s: %s\n", k, m[k])
	}
	return sb.String()
}

// displayName is "namespace/name" in lists that span namespaces.
func displayName(obj metav1.Object, withNamespace bool) string {
	if withNamespace {
		return obj.GetNamespace() + "/" + obj.GetName()
	}
	return obj.GetName()
}

func formatAge(obj metav1.Object) string {
	return formatDuration(time.Since(obj.GetCreationTimestamp().Time).Round(time.Second))
}

func formatPod(pod *corev1.Pod) string {
	result := fmt.Sprintf("Pod: %s\n", pod.Name)
	result += fmt.Sprintf("Namespace: %s\n", pod.Namespace)
	result += fmt.Sprintf("Status: %s\n", pod.Status.Phase)
	result += fmt.Sprintf("Node: %s\n", pod.Spec.NodeName)
	result += fmt.Sprintf("IP: %s\n", pod.Status.PodIP)
	result += fmt.Sprintf("Created: %s\n", pod.CreationTimestamp.Time.Format(time.RFC3339))

	result += "\nContainers:\n"
	for i, container := range pod.Spec.Containers {
		result += fmt.Sprintf("%d. %s (Image: %s)\n", i+1, container.Name, container.Image)
		for _, status := range pod.Status.ContainerStatuses {
			if status.Name == container.Name {
				result += formatContainerStatus(status)
				break
			}
		}
	}

	result += formatMap("Labels", pod.Labels)

	return result
}

func formatContainerStatus(status corev1.ContainerStatus) string {
	ready := "Not Ready"
	if status.Ready {
		ready = "Ready"
	}
	result := fmt.Sprintf("   Status: %s, Restarts: %d\n", ready, status.RestartCount)

	switch state := status.State; {
	case state.Running != nil:
		result += fmt.Sprintf("   Started At: %s\n", state.Running.StartedAt.Format(time.RFC3339))
	case state.Waiting != nil:
		result += fmt.Sprintf("   Waiting: %s - %s\n", state.Waiting.Reason, state.Waiting.Message)
	case state.Terminated != nil:
		result += fmt.Sprintf("   Terminated: %s - %s (Exit Code: %d)\n",
			state.Terminated.Reason, state.Terminated.Message, state.Terminated.ExitCode)
	}
	return result
}

func formatPodList(pods *corev1.PodList, allNamespaces bool, limit int64, resultText string) string {
	for _, pod := range pods.Items {
		ready, restarts := 0, 0
		for _, status := range pod.Status.ContainerStatuses {
			if status.Ready {
				ready++
			}
			restarts += int(status.RestartCount)
		}

		resultText += fmt.Sprintf("• %s: %s (%d/%d) - IP: %s - Age: %s",
			displayName(&pod, allNamespaces), pod.Status.Phase, ready, len(pod.Status.ContainerStatuses), pod.Status.PodIP, formatAge(&pod))
		if pod.Spec.NodeName != "" {
			resultText += fmt.Sprintf(" - Node: %s", pod.Spec.NodeName)
		}
		if restarts > 0 {
			resultText += fmt.Sprintf(" - Restarts: %d", restarts)
		}
		resultText += "\n"
	}

	resultText += fmt.Sprintf("\nTotal: %d pod(s)", len(pods.Items))
	if limit > 0 && int64(len(pods.Items)) == limit {
		resultText += fmt.Sprintf(" (limited to %d results)", limit)
	}

	return resultText
}

func formatDeploymentList(deployments *appsv1.DeploymentList) string {
	var resultText string
	for _, deployment := range deployments.Items {

		resultText += fmt.Sprintf("• %s/%s: %d/%d replicas ready - Age: %s\n",
			deployment.Namespace,
			deployment.Name,
			deployment.Status.ReadyReplicas,
			deployment.Status.Replicas,
			formatAge(&deployment),
		)
	}

	return resultText
}

// formatDeployment formats a deployment for display
func formatDeployment(deployment *appsv1.Deployment) string {
	result := formatDeploymentHeader(deployment)
	result += fmt.Sprintf("Ready: %d\n", deployment.Status.ReadyReplicas)
	result += formatDeploymentConditions(deployment.Status.Conditions, false)
	result += formatMap("Selector", deployment.Spec.Selector.MatchLabels)
	result += formatMap("Labels", deployment.Labels)
	result += formatDeploymentStrategy(deployment.Spec.Strategy)
	result += formatPodTemplate(deployment.Spec.Template)
	return result
}

func formatDeploymentHeader(deployment *appsv1.Deployment) string {
	result := fmt.Sprintf("Deployment: %s\n", deployment.Name)
	result += fmt.Sprintf("Namespace: %s\n", deployment.Namespace)
	result += fmt.Sprintf("Replicas: %d/%d (available/total)\n", deployment.Status.AvailableReplicas, desiredReplicas(deployment))
	result += fmt.Sprintf("Created: %s\n", deployment.CreationTimestamp.Format(time.RFC3339))
	return result
}

func desiredReplicas(deployment *appsv1.Deployment) int32 {
	if deployment.Spec.Replicas == nil {
		return 0
	}
	return *deployment.Spec.Replicas
}

func formatDeploymentConditions(conditions []appsv1.DeploymentCondition, withReason bool) string {
	if len(conditions) == 0 {
		return ""
	}
	result := "\nConditions:\n"
	for _, condition := range conditions {
		result += fmt.Sprintf("- Type: %s, Status: %s, Last Update: %s\n",
			condition.Type, condition.Status, condition.LastUpdateTime.Format(time.RFC3339))
		if condition.Message != "" {
			result += fmt.Sprintf("  Message: %s\n", condition.Message)
		}
		if withReason && condition.Reason != "" {
			result += fmt.Sprintf("  Reason: %s\n", condition.Reason)
		}
	}
	return result
}

func formatDeploymentStrategy(strategy appsv1.DeploymentStrategy) string {
	result := fmt.Sprintf("\nStrategy: %s\n", strategy.Type)
	if strategy.Type != appsv1.RollingUpdateDeploymentStrategyType || strategy.RollingUpdate == nil {
		return result
	}
	if strategy.RollingUpdate.MaxUnavailable != nil {
		result += fmt.Sprintf("Max Unavailable: %s\n", strategy.RollingUpdate.MaxUnavailable.String())
	}
	if strategy.RollingUpdate.MaxSurge != nil {
		result += fmt.Sprintf("Max Surge: %s\n", strategy.RollingUpdate.MaxSurge.String())
	}
	return result
}

func formatPodTemplate(template corev1.PodTemplateSpec) string {
	var result string
	if len(template.Spec.Containers) > 0 {
		result += "\nContainers:\n"
		for i, container := range template.Spec.Containers {
			result += fmt.Sprintf("%d. ", i+1) + formatContainer(container)
		}
	}
	if len(template.Spec.Volumes) > 0 {
		result += "\nVolumes:\n"
		for _, volume := range template.Spec.Volumes {
			result += fmt.Sprintf("- %s\n  Type: %s\n", volume.Name, volumeType(volume))
		}
	}
	return result + formatMap("Pod Labels", template.Labels)
}

func formatContainer(container corev1.Container) string {
	result := fmt.Sprintf("%s (Image: %s)\n", container.Name, container.Image)

	if len(container.Ports) > 0 {
		result += "   Ports:\n"
		for _, port := range container.Ports {
			result += fmt.Sprintf("   - %d/%s\n", port.ContainerPort, port.Protocol)
		}
	}

	if len(container.Env) > 0 {
		result += "   Environment:\n"
		for _, env := range container.Env {
			value := env.Value
			if env.ValueFrom != nil {
				value = "<set from source>"
			}
			result += fmt.Sprintf("   - %s: %s\n", env.Name, value)
		}
	}

	if container.Resources.Limits != nil || container.Resources.Requests != nil {
		result += "   Resources:\n"
		result += formatResources("Limits", container.Resources.Limits)
		result += formatResources("Requests", container.Resources.Requests)
	}

	return result + fmt.Sprintf("   Image Pull Policy: %s\n", container.ImagePullPolicy)
}

func formatResources(title string, resources corev1.ResourceList) string {
	if resources == nil {
		return ""
	}
	result := fmt.Sprintf("     %s:\n", title)
	for _, name := range slices.Sorted(maps.Keys(resources)) {
		quantity := resources[name]
		result += fmt.Sprintf("     - %s: %s\n", name, quantity.String())
	}
	return result
}

func volumeType(volume corev1.Volume) string {
	switch {
	case volume.PersistentVolumeClaim != nil:
		return fmt.Sprintf("PersistentVolumeClaim (Claim: %s)", volume.PersistentVolumeClaim.ClaimName)
	case volume.ConfigMap != nil:
		return fmt.Sprintf("ConfigMap (Name: %s)", volume.ConfigMap.Name)
	case volume.Secret != nil:
		return fmt.Sprintf("Secret (Name: %s)", volume.Secret.SecretName)
	case volume.EmptyDir != nil:
		return "EmptyDir"
	default:
		return "Other"
	}
}

// formatService formats a service for display
func formatService(svc *corev1.Service) string {
	result := fmt.Sprintf("Service: %s\n", svc.Name)
	result += fmt.Sprintf("Namespace: %s\n", svc.Namespace)
	result += fmt.Sprintf("Type: %s\n", svc.Spec.Type)
	result += fmt.Sprintf("ClusterIP: %s\n", svc.Spec.ClusterIP)
	if ips := externalIPs(svc); len(ips) > 0 {
		result += fmt.Sprintf("External IP(s): %s\n", strings.Join(ips, ", "))
	}
	result += fmt.Sprintf("Created: %s\n", svc.CreationTimestamp.Format(time.RFC3339))

	if len(svc.Spec.Ports) > 0 {
		result += "\nPorts:\n"
		for i, port := range svc.Spec.Ports {
			result += fmt.Sprintf("%d. %s\n", i+1, formatServicePort(port))
		}
	}

	result += formatMap("Selector", svc.Spec.Selector)
	result += formatMap("Labels", svc.Labels)

	return result
}

func formatServicePort(port corev1.ServicePort) string {
	var result string
	if port.Name != "" {
		result = port.Name + ": "
	}
	result += fmt.Sprintf("%d → %s", port.Port, port.TargetPort.String())
	if port.NodePort > 0 {
		result += fmt.Sprintf(" (NodePort: %d)", port.NodePort)
	}
	return result + fmt.Sprintf(" [%s]", port.Protocol)
}

// externalIPs prefers the addresses a load balancer has assigned.
func externalIPs(svc *corev1.Service) []string {
	if len(svc.Status.LoadBalancer.Ingress) == 0 {
		return svc.Spec.ExternalIPs
	}
	var ips []string
	for _, ingress := range svc.Status.LoadBalancer.Ingress {
		if address := cmp.Or(ingress.IP, ingress.Hostname); address != "" {
			ips = append(ips, address)
		}
	}
	return ips
}

// formatServiceList formats a list of services for display
func formatServiceList(services *corev1.ServiceList, includeNamespace bool) string {
	var result strings.Builder

	for _, svc := range services.Items {
		var ports []string
		for _, port := range svc.Spec.Ports {
			number := fmt.Sprint(port.Port)
			if port.NodePort > 0 {
				number += fmt.Sprintf(":%d", port.NodePort)
			}
			ports = append(ports, fmt.Sprintf("%s/%s", number, port.Protocol))
		}

		fmt.Fprintf(&result, "• %s: Type=%s, ClusterIP=%s, ExternalIP=%s, Ports=%s, Age=%s\n",
			displayName(&svc, includeNamespace),
			svc.Spec.Type,
			cmp.Or(svc.Spec.ClusterIP, none),
			joinOr(externalIPs(&svc), ",", none),
			joinOr(ports, ",", none),
			formatAge(&svc))
	}

	fmt.Fprintf(&result, "\nTotal: %d service(s)", len(services.Items))

	return result.String()
}

// joinOr returns fallback when there is nothing to join.
func joinOr(items []string, sep, fallback string) string {
	if len(items) == 0 {
		return fallback
	}
	return strings.Join(items, sep)
}

// formatDeploymentDetailed adds the condition reasons and the rollout counts.
func formatDeploymentDetailed(deployment *appsv1.Deployment) string {
	result := formatDeploymentHeader(deployment)
	result += formatDeploymentConditions(deployment.Status.Conditions, true)
	result += formatMap("Selector", deployment.Spec.Selector.MatchLabels)
	result += formatDeploymentStrategy(deployment.Spec.Strategy)
	result += formatPodTemplate(deployment.Spec.Template)

	result += "\nStatus Summary:\n"
	result += fmt.Sprintf("- Ready: %d/%d\n", deployment.Status.ReadyReplicas, desiredReplicas(deployment))
	result += fmt.Sprintf("- Up-to-date: %d\n", deployment.Status.UpdatedReplicas)
	result += fmt.Sprintf("- Available: %d\n", deployment.Status.AvailableReplicas)

	return result
}

// formatDuration formats a time.Duration in a human-readable way similar to kubectl
func formatDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		days := int(d.Hours() / 24)
		return fmt.Sprintf("%dd", days)
	}
}

func formatNamespace(ns *corev1.Namespace) string {
	result := fmt.Sprintf("Namespace: %s\n", ns.Name)
	result += fmt.Sprintf("Status: %s\n", ns.Status.Phase)
	result += fmt.Sprintf("Created: %s\n", ns.CreationTimestamp.Time.Format(time.RFC3339))

	result += formatMap("Labels", ns.Labels)

	result += formatMap("Annotations", ns.Annotations)

	return result
}

func formatNamespaceList(namespaces *corev1.NamespaceList, labelSelector string) string {
	var result strings.Builder

	if labelSelector != "" {
		fmt.Fprintf(&result, "Namespaces matching label selector '%s':\n", labelSelector)
	} else {
		result.WriteString("Namespaces:\n")
	}

	for _, ns := range namespaces.Items {
		status := string(ns.Status.Phase)
		if status == "" {
			status = "Active"
		}

		fmt.Fprintf(&result, "• %s: Status=%s, Age=%s",
			ns.Name, status, formatAge(&ns))

		if len(ns.Labels) > 0 {
			labelCount := len(ns.Labels)
			fmt.Fprintf(&result, " - Labels: %d", labelCount)
		}

		result.WriteString("\n")
	}

	fmt.Fprintf(&result, "\nTotal: %d namespace(s)", len(namespaces.Items))

	return result.String()
}

func formatConfigMap(cm *corev1.ConfigMap) string {
	result := fmt.Sprintf("ConfigMap: %s\n", cm.Name)
	result += fmt.Sprintf("Namespace: %s\n", cm.Namespace)
	result += fmt.Sprintf("Created: %s\n", cm.CreationTimestamp.Time.Format(time.RFC3339))

	if len(cm.Data) > 0 {
		result += "\nData:\n"
		for _, k := range slices.Sorted(maps.Keys(cm.Data)) {
			v := cm.Data[k]
			if len(v) > 100 {
				result += fmt.Sprintf("- %s: %s... (%d bytes)\n", k, v[:100], len(v))
			} else {
				result += fmt.Sprintf("- %s: %s\n", k, v)
			}
		}
	}

	if len(cm.BinaryData) > 0 {
		result += "\nBinary Data:\n"
		for _, k := range slices.Sorted(maps.Keys(cm.BinaryData)) {
			v := cm.BinaryData[k]
			result += fmt.Sprintf("- %s: (%d bytes)\n", k, len(v))
		}
	}

	result += formatMap("Labels", cm.Labels)

	result += formatMap("Annotations", cm.Annotations)

	return result
}

func formatConfigMapList(configMaps *corev1.ConfigMapList, includeNamespace bool) string {
	var result strings.Builder

	for _, cm := range configMaps.Items {
		dataCount := len(cm.Data) + len(cm.BinaryData)

		fmt.Fprintf(&result, "• %s: Data=%d, Age=%s",
			displayName(&cm, includeNamespace), dataCount, formatAge(&cm))

		if len(cm.Labels) > 0 {
			fmt.Fprintf(&result, " - Labels: %d", len(cm.Labels))
		}

		result.WriteString("\n")
	}

	fmt.Fprintf(&result, "\nTotal: %d ConfigMap(s)", len(configMaps.Items))

	return result.String()
}

func formatSecret(secret *corev1.Secret) string {
	result := fmt.Sprintf("Secret: %s\n", secret.Name)
	result += fmt.Sprintf("Namespace: %s\n", secret.Namespace)
	result += fmt.Sprintf("Type: %s\n", secret.Type)
	result += fmt.Sprintf("Created: %s\n", secret.CreationTimestamp.Time.Format(time.RFC3339))

	if len(secret.Data) > 0 {
		result += "\nData (keys only - values masked):\n"
		for _, k := range slices.Sorted(maps.Keys(secret.Data)) {
			v := secret.Data[k]
			result += fmt.Sprintf("- %s: (%d bytes)\n", k, len(v))
		}
	}

	result += formatMap("Labels", secret.Labels)

	if len(secret.Annotations) > 0 {
		result += "\nAnnotations:\n"
		for _, k := range slices.Sorted(maps.Keys(secret.Annotations)) {
			v := secret.Annotations[k]
			if k == corev1.LastAppliedConfigAnnotation {
				v = "(masked - contains secret data)"
			}
			result += fmt.Sprintf("- %s: %s\n", k, v)
		}
	}

	return result
}

func formatSecretList(secrets *corev1.SecretList, includeNamespace bool) string {
	var result strings.Builder

	for _, secret := range secrets.Items {
		dataCount := len(secret.Data)

		fmt.Fprintf(&result, "• %s: Type=%s, Data=%d, Age=%s",
			displayName(&secret, includeNamespace), secret.Type, dataCount, formatAge(&secret))

		if len(secret.Labels) > 0 {
			fmt.Fprintf(&result, " - Labels: %d", len(secret.Labels))
		}

		result.WriteString("\n")
	}

	fmt.Fprintf(&result, "\nTotal: %d Secret(s)", len(secrets.Items))

	return result.String()
}

func formatJob(job *batchv1.Job) string {
	result := fmt.Sprintf("Job: %s\n", job.Name)
	result += fmt.Sprintf("Namespace: %s\n", job.Namespace)

	if job.Spec.Completions != nil {
		result += fmt.Sprintf("Succeeded/Completions: %d/%d\n", job.Status.Succeeded, *job.Spec.Completions)
	}
	if job.Spec.Parallelism != nil {
		result += fmt.Sprintf("Parallelism: %d\n", *job.Spec.Parallelism)
	}

	if job.Status.Active > 0 {
		result += fmt.Sprintf("Active: %d\n", job.Status.Active)
	}
	if job.Status.Failed > 0 {
		result += fmt.Sprintf("Failed: %d\n", job.Status.Failed)
	}

	result += fmt.Sprintf("Created: %s\n", job.CreationTimestamp.Time.Format(time.RFC3339))
	result += fmt.Sprintf("Succeeded: %d\n", job.Status.Succeeded)

	if job.Status.StartTime != nil {
		result += fmt.Sprintf("Start Time: %s\n", job.Status.StartTime.Time.Format(time.RFC3339))
	}
	if job.Status.CompletionTime != nil {
		result += fmt.Sprintf("Completion Time: %s\n", job.Status.CompletionTime.Time.Format(time.RFC3339))
		duration := job.Status.CompletionTime.Time.Sub(job.Status.StartTime.Time)
		result += fmt.Sprintf("Duration: %s\n", formatDuration(duration))
	}

	result += formatMap("Labels", job.Labels)

	result += fmt.Sprintf("\nImage: %s\n", job.Spec.Template.Spec.Containers[0].Image)

	return result
}

func formatJobList(jobs *batchv1.JobList, includeNamespace bool) string {
	var result strings.Builder

	if includeNamespace {
		result.WriteString("Jobs across all namespaces:\n")
	} else {
		fmt.Fprintf(&result, "Jobs in namespace %q:\n", jobs.Items[0].Namespace)
	}

	for _, job := range jobs.Items {
		completions := "0"
		if job.Spec.Completions != nil {
			completions = fmt.Sprintf("%d", *job.Spec.Completions)
		}

		status := fmt.Sprintf("%d/%s", job.Status.Succeeded, completions)
		if job.Status.Active > 0 {
			status += fmt.Sprintf(" (Active: %d)", job.Status.Active)
		}
		if job.Status.Failed > 0 {
			status += fmt.Sprintf(" (Failed: %d)", job.Status.Failed)
		}

		fmt.Fprintf(&result, "• %s: %s - Age: %s",
			displayName(&job, includeNamespace), status, formatAge(&job))

		if len(job.Labels) > 0 {
			fmt.Fprintf(&result, " - Labels: %d", len(job.Labels))
		}

		result.WriteString("\n")
	}

	fmt.Fprintf(&result, "\nTotal: %d Job(s)", len(jobs.Items))

	return result.String()
}

func formatCronJob(cronJob *batchv1.CronJob) string {
	result := fmt.Sprintf("CronJob: %s\n", cronJob.Name)
	result += fmt.Sprintf("Namespace: %s\n", cronJob.Namespace)
	result += fmt.Sprintf("Schedule: %s\n", cronJob.Spec.Schedule)

	suspended := "No"
	if cronJob.Spec.Suspend != nil && *cronJob.Spec.Suspend {
		suspended = "Yes"
	}
	result += fmt.Sprintf("Suspend: %s\n", suspended)

	result += fmt.Sprintf("Concurrency Policy: %s\n", cronJob.Spec.ConcurrencyPolicy)

	if cronJob.Status.LastScheduleTime != nil {
		result += fmt.Sprintf("Last Schedule: %s\n", cronJob.Status.LastScheduleTime.Time.Format(time.RFC3339))
	}

	if cronJob.Status.LastSuccessfulTime != nil {
		result += fmt.Sprintf("Last Successful: %s\n", cronJob.Status.LastSuccessfulTime.Time.Format(time.RFC3339))
	}

	result += fmt.Sprintf("Active Jobs: %d\n", len(cronJob.Status.Active))
	result += fmt.Sprintf("Created: %s\n", cronJob.CreationTimestamp.Time.Format(time.RFC3339))

	if cronJob.Spec.SuccessfulJobsHistoryLimit != nil {
		result += fmt.Sprintf("Successful Jobs History Limit: %d\n", *cronJob.Spec.SuccessfulJobsHistoryLimit)
	}
	if cronJob.Spec.FailedJobsHistoryLimit != nil {
		result += fmt.Sprintf("Failed Jobs History Limit: %d\n", *cronJob.Spec.FailedJobsHistoryLimit)
	}
	if cronJob.Spec.StartingDeadlineSeconds != nil {
		result += fmt.Sprintf("Starting Deadline Seconds: %d\n", *cronJob.Spec.StartingDeadlineSeconds)
	}

	result += formatMap("Labels", cronJob.Labels)

	if len(cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers) > 0 {
		result += fmt.Sprintf("\nImage: %s\n", cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers[0].Image)
	}

	return result
}

func formatCronJobList(cronJobs *batchv1.CronJobList, includeNamespace bool) string {
	var result strings.Builder

	switch {
	case includeNamespace:
		result.WriteString("CronJobs across all namespaces:\n")
	case len(cronJobs.Items) > 0:
		fmt.Fprintf(&result, "CronJobs in namespace %q:\n", cronJobs.Items[0].Namespace)
	default:
		result.WriteString("CronJobs in namespace:\n")
	}

	for _, cronJob := range cronJobs.Items {
		suspended := "Active"
		if cronJob.Spec.Suspend != nil && *cronJob.Spec.Suspend {
			suspended = "Suspended"
		}

		lastSchedule := none
		if cronJob.Status.LastScheduleTime != nil {
			lastSchedule = formatDuration(time.Since(cronJob.Status.LastScheduleTime.Time))
		}

		fmt.Fprintf(&result, "• %s: Schedule=%s, %s, LastSchedule=%s, Active=%d, Age=%s",
			displayName(&cronJob, includeNamespace), cronJob.Spec.Schedule, suspended, lastSchedule, len(cronJob.Status.Active), formatAge(&cronJob))

		if len(cronJob.Labels) > 0 {
			fmt.Fprintf(&result, " - Labels: %d", len(cronJob.Labels))
		}

		result.WriteString("\n")
	}

	fmt.Fprintf(&result, "\nTotal: %d CronJob(s)", len(cronJobs.Items))

	return result.String()
}

func formatIngress(ingress *networkingv1.Ingress) string {
	result := fmt.Sprintf("Ingress: %s\n", ingress.Name)
	result += fmt.Sprintf("Namespace: %s\n", ingress.Namespace)
	if ingress.Spec.IngressClassName != nil {
		result += fmt.Sprintf("Ingress Class: %s\n", *ingress.Spec.IngressClassName)
	}
	result += fmt.Sprintf("Created: %s\n", ingress.CreationTimestamp.Time.Format(time.RFC3339))

	result += formatDefaultBackend(ingress.Spec.DefaultBackend)
	result += formatIngressRules(ingress.Spec.Rules)
	result += formatIngressTLS(ingress.Spec.TLS)
	result += formatIngressAddresses(ingress.Status.LoadBalancer.Ingress)
	result += formatMap("Labels", ingress.Labels)
	result += formatMap("Annotations", ingress.Annotations)

	return result
}

func formatDefaultBackend(backend *networkingv1.IngressBackend) string {
	if backend == nil {
		return ""
	}
	result := "\nDefault Backend:\n"
	if backend.Service != nil {
		result += fmt.Sprintf("  Service: %s\n", backend.Service.Name)
		if port := backendPort(backend.Service.Port); port != "" {
			result += fmt.Sprintf("  Port: %s\n", port)
		}
	}
	return result
}

func backendPort(port networkingv1.ServiceBackendPort) string {
	if port.Number > 0 {
		return fmt.Sprint(port.Number)
	}
	return port.Name
}

func formatIngressRules(rules []networkingv1.IngressRule) string {
	if len(rules) == 0 {
		return ""
	}
	result := "\nRules:\n"
	for _, rule := range rules {
		result += fmt.Sprintf("  Host: %s\n", cmp.Or(rule.Host, "*"))
		if rule.HTTP == nil {
			continue
		}
		for _, path := range rule.HTTP.Paths {
			result += formatIngressPath(path)
		}
	}
	return result
}

func formatIngressPath(path networkingv1.HTTPIngressPath) string {
	service := path.Backend.Service
	if service == nil {
		return ""
	}
	pathType := networkingv1.PathTypePrefix
	if path.PathType != nil {
		pathType = *path.PathType
	}
	return fmt.Sprintf("    %s (%s) → %s:%s\n", cmp.Or(path.Path, "/"), pathType, service.Name, backendPort(service.Port))
}

func formatIngressTLS(entries []networkingv1.IngressTLS) string {
	if len(entries) == 0 {
		return ""
	}
	result := "\nTLS:\n"
	for _, tls := range entries {
		if len(tls.Hosts) > 0 {
			result += fmt.Sprintf("  Hosts: %s\n", strings.Join(tls.Hosts, ", "))
		}
		if tls.SecretName != "" {
			result += fmt.Sprintf("  Secret: %s\n", tls.SecretName)
		}
	}
	return result
}

func formatIngressAddresses(addresses []networkingv1.IngressLoadBalancerIngress) string {
	if len(addresses) == 0 {
		return ""
	}
	result := "\nLoad Balancer:\n"
	for _, address := range addresses {
		if address.IP != "" {
			result += fmt.Sprintf("  IP: %s\n", address.IP)
		}
		if address.Hostname != "" {
			result += fmt.Sprintf("  Hostname: %s\n", address.Hostname)
		}
	}
	return result
}

func formatIngressList(ingresses *networkingv1.IngressList, includeNamespace bool) string {
	var result strings.Builder

	switch {
	case includeNamespace:
		result.WriteString("Ingresses across all namespaces:\n")
	case len(ingresses.Items) > 0:
		fmt.Fprintf(&result, "Ingresses in namespace %q:\n", ingresses.Items[0].Namespace)
	default:
		result.WriteString("Ingresses in namespace:\n")
	}

	for _, ingress := range ingresses.Items {
		var hosts []string
		for _, rule := range ingress.Spec.Rules {
			if rule.Host != "" {
				hosts = append(hosts, rule.Host)
			}
		}

		address := "<pending>"
		if lbs := ingress.Status.LoadBalancer.Ingress; len(lbs) > 0 {
			address = cmp.Or(lbs[0].IP, lbs[0].Hostname, address)
		}

		ingressClass := none
		if ingress.Spec.IngressClassName != nil {
			ingressClass = *ingress.Spec.IngressClassName
		}

		fmt.Fprintf(&result, "• %s: Class=%s, Hosts=%s, Address=%s, Age=%s",
			displayName(&ingress, includeNamespace), ingressClass, joinOr(hosts, ", ", "*"), address, formatAge(&ingress))

		if len(ingress.Spec.TLS) > 0 {
			result.WriteString(" [TLS]")
		}

		if len(ingress.Labels) > 0 {
			fmt.Fprintf(&result, " - Labels: %d", len(ingress.Labels))
		}

		result.WriteString("\n")
	}

	fmt.Fprintf(&result, "\nTotal: %d Ingress(es)", len(ingresses.Items))

	return result.String()
}
