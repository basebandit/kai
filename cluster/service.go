package cluster

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/basebandit/kai"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/util/retry"
)

// Service represents a Kubernetes service configuration
type Service struct {
	Name            string
	Namespace       string
	Labels          map[string]interface{}
	Selector        map[string]interface{}
	Type            string
	Ports           []ServicePort
	ClusterIP       string
	ExternalIPs     []string
	ExternalName    string
	SessionAffinity string

	// Page selects which part of a List to return.
	Page kai.Page
}

// ServicePort represents a service port configuration
type ServicePort struct {
	Name       string
	Port       int32
	TargetPort interface{} // Can be int32 or string
	NodePort   int32
	Protocol   string
}

// Create creates a new service in the cluster
func (s *Service) Create(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// Verify the namespace exists
	err = checkNamespace(timeoutCtx, client, s.Namespace)
	if err != nil {
		return result, err
	}

	// Validate service
	if err := s.validate(); err != nil {
		return result, err
	}

	// Convert labels and selector to string maps
	labels := convertToStringMap(s.Labels)
	selector := convertToStringMap(s.Selector)

	// Create the service object
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      s.Name,
			Namespace: s.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Selector: selector,
		},
	}

	// Set service type if specified
	if s.Type != "" {
		serviceType, err := toServiceType(s.Type)
		if err != nil {
			return result, err
		}
		service.Spec.Type = serviceType
	}

	// Set ClusterIP if specified
	if s.ClusterIP != "" {
		service.Spec.ClusterIP = s.ClusterIP
	}

	// Set ExternalName if service type is ExternalName
	if s.Type == "ExternalName" && s.ExternalName != "" {
		service.Spec.ExternalName = s.ExternalName
	}

	// Set ExternalIPs if specified
	if len(s.ExternalIPs) > 0 {
		service.Spec.ExternalIPs = s.ExternalIPs
	}

	// Set SessionAffinity if specified
	if s.SessionAffinity != "" {
		affinity, err := toAffinity(s.SessionAffinity)
		if err != nil {
			return result, err
		}
		service.Spec.SessionAffinity = affinity
	}

	// Set ports if specified
	if len(s.Ports) > 0 {
		nodePortAllowed := service.Spec.Type == corev1.ServiceTypeNodePort || service.Spec.Type == corev1.ServiceTypeLoadBalancer
		for _, port := range s.Ports {
			if port.NodePort != 0 && !nodePortAllowed {
				return result, fmt.Errorf("nodePort can only be specified for NodePort or LoadBalancer service types")
			}
			servicePort, err := toServicePort(port)
			if err != nil {
				return result, err
			}
			service.Spec.Ports = append(service.Spec.Ports, servicePort)
		}
	} else {
		return result, errors.New("at least one port must be specified")
	}

	createdService, err := client.CoreV1().Services(s.Namespace).Create(timeoutCtx, service, metav1.CreateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to create service: %w", err)
	}

	result = fmt.Sprintf("Service %q created successfully in namespace %q", createdService.Name, createdService.Namespace)
	result += fmt.Sprintf(" (Type: %s)", createdService.Spec.Type)

	// Add ports to result
	if len(createdService.Spec.Ports) > 0 {
		result += "\nPorts:"
		for _, port := range createdService.Spec.Ports {
			portInfo := fmt.Sprintf("\n- %d", port.Port)
			if port.Name != "" {
				portInfo += fmt.Sprintf(" (%s)", port.Name)
			}

			targetPort := port.TargetPort.String()
			portInfo += fmt.Sprintf(" → %s", targetPort)

			if port.NodePort > 0 {
				portInfo += fmt.Sprintf(" (NodePort: %d)", port.NodePort)
			}

			portInfo += fmt.Sprintf(" [%s]", port.Protocol)
			result += portInfo
		}
	}

	// Add ClusterIP to result
	if createdService.Spec.ClusterIP != "" && createdService.Spec.ClusterIP != "None" {
		result += fmt.Sprintf("\nClusterIP: %s", createdService.Spec.ClusterIP)
	}

	return result, nil
}

// Get retrieves information about a specific service
func (s *Service) Get(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string
	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, err
	}

	// Verify the namespace exists
	err = checkNamespace(ctx, client, s.Namespace)
	if err != nil {
		return result, err
	}

	// Use retry for potential transient issues
	var service *corev1.Service
	err = retry.OnError(retry.DefaultRetry, isTransient, func() error {
		var getErr error
		service, getErr = client.CoreV1().Services(s.Namespace).Get(ctx, s.Name, metav1.GetOptions{})
		return getErr
	})

	if err != nil {
		if apierrors.IsNotFound(err) {
			return result, fmt.Errorf("service '%s' not found in namespace '%s'", s.Name, s.Namespace)
		}
		return result, fmt.Errorf("failed to get service '%s' in namespace '%s': %w", s.Name, s.Namespace, err)
	}

	result = formatService(service)

	return result, nil
}

// List lists services in the specified namespace or across all namespaces
func (s *Service) List(ctx context.Context, cm kai.ClusterManager, allNamespaces bool, labelSelector string) (string, error) {
	var result string
	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	listOptions := pageOptions(s.Page, metav1.ListOptions{
		LabelSelector: labelSelector,
	})

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	// If namespace is empty but allNamespaces is false, use the current namespace
	namespace := s.Namespace
	if namespace == "" && !allNamespaces {
		namespace = cm.GetCurrentNamespace()
	}

	if allNamespaces {
		services, err := client.CoreV1().Services("").List(timeoutCtx, listOptions)
		if err != nil {
			return result, fmt.Errorf("failed to list services: %w", err)
		}

		if len(services.Items) == 0 {
			result = "No services found across all namespaces"
			return result, nil
		}
		result = "Services across all namespaces:\n"
		result += formatServiceList(services, true) + moreResults(services)
	} else {
		// First verify the namespace exists
		err = checkNamespace(timeoutCtx, client, namespace)
		if err != nil {
			return result, err
		}

		services, err := client.CoreV1().Services(namespace).List(timeoutCtx, listOptions)
		if err != nil {
			return result, fmt.Errorf("failed to list services: %w", err)
		}

		if len(services.Items) == 0 {
			result = fmt.Sprintf("No services found in namespace %q", namespace)
			return result, nil
		}

		result = fmt.Sprintf("Services in namespace %q:\n", namespace)
		result += formatServiceList(services, false) + moreResults(services)
	}

	return result, nil
}

// Delete deletes a service or services that match the given criteria from the cluster
func (s *Service) Delete(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	err = checkNamespace(timeoutCtx, client, s.Namespace)
	if err != nil {
		return result, err
	}

	if s.Name != "" {
		// Delete the specific service
		deleteOptions := metav1.DeleteOptions{}
		err = client.CoreV1().Services(s.Namespace).Delete(timeoutCtx, s.Name, deleteOptions)
		if err != nil {
			return result, fmt.Errorf("failed to delete service %q from namespace %q: %w", s.Name, s.Namespace, err)
		}

		result = fmt.Sprintf("Service %q deleted successfully from namespace %q", s.Name, s.Namespace)
		return result, nil
	}

	// If name is not provided but labels are, delete services matching the label selector
	if len(s.Labels) > 0 {
		// Convert labels to string map for the selector
		labelSelector := ""
		for k, v := range s.Labels {
			if labelSelector != "" {
				labelSelector += ","
			}
			switch val := v.(type) {
			case string:
				labelSelector += fmt.Sprintf("%s=%s", k, val)
			default:
				labelSelector += fmt.Sprintf("%s=%v", k, val)
			}
		}

		// List services matching the selector
		listOptions := metav1.ListOptions{
			LabelSelector: labelSelector,
		}

		serviceList, err := client.CoreV1().Services(s.Namespace).List(timeoutCtx, listOptions)
		if err != nil {
			return result, fmt.Errorf("failed to list services with label selector %q in namespace %q: %w", labelSelector, s.Namespace, err)
		}

		if len(serviceList.Items) == 0 {
			return result, fmt.Errorf("no services found with label selector %q in namespace %q", labelSelector, s.Namespace)
		}

		// Delete each matching service
		deleteOptions := metav1.DeleteOptions{}
		deletedCount := 0
		deletedNames := []string{}

		for _, service := range serviceList.Items {
			err = client.CoreV1().Services(s.Namespace).Delete(timeoutCtx, service.Name, deleteOptions)
			if err != nil {
				// Continue trying to delete other services even if one fails
				result += fmt.Sprintf("Failed to delete service %q: %v\n", service.Name, err)
			} else {
				deletedCount++
				deletedNames = append(deletedNames, service.Name)
			}
		}

		if deletedCount == 0 {
			return result, fmt.Errorf("failed to delete any services with label selector %q in namespace %q", labelSelector, s.Namespace)
		}

		result = fmt.Sprintf("Deleted %d services with label selector %q from namespace %q:\n- %s",
			deletedCount, labelSelector, s.Namespace, strings.Join(deletedNames, "\n- "))
		return result, nil
	}

	return result, errors.New("either service name or label selector must be provided")
}

// validate validates the service parameters
func (s *Service) validate() error {
	// Name is required
	if s.Name == "" {
		return errors.New("service name is required")
	}

	// Namespace is required
	if s.Namespace == "" {
		return errors.New("namespace is required")
	}

	// Service type validation
	if s.Type != "" {
		validTypes := map[string]bool{
			"ClusterIP":    true,
			"NodePort":     true,
			"LoadBalancer": true,
			"ExternalName": true,
		}
		if !validTypes[s.Type] {
			return fmt.Errorf("invalid service type: %s", s.Type)
		}
	}

	// Validate ports
	for i, port := range s.Ports {
		if port.Port <= 0 {
			return fmt.Errorf("port %d: port number must be positive", i)
		}

		if port.Protocol != "" {
			protocol := strings.ToUpper(port.Protocol)
			if protocol != "TCP" && protocol != "UDP" && protocol != "SCTP" {
				return fmt.Errorf("port %d: invalid protocol: %s", i, port.Protocol)
			}
		}

		if port.NodePort < 0 {
			return fmt.Errorf("port %d: nodePort must be non-negative", i)
		}
	}

	// If service type is ExternalName, ExternalName must be provided
	if s.Type == "ExternalName" && s.ExternalName == "" {
		return errors.New("externalName must be specified for ExternalName service type")
	}

	return nil
}

// Update updates an existing service in the cluster
func (s *Service) Update(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return s.tryUpdate(ctx, cm) })
}

func (s *Service) tryUpdate(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	service, err := client.CoreV1().Services(s.Namespace).Get(timeoutCtx, s.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get service: %w", err)
	}

	if err := s.applyTo(service); err != nil {
		return result, err
	}

	updatedService, err := client.CoreV1().Services(s.Namespace).Update(timeoutCtx, service, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to update service: %w", err)
	}

	result = fmt.Sprintf("Service %q updated successfully in namespace %q (Type: %s)", updatedService.Name, updatedService.Namespace, updatedService.Spec.Type)
	return result, nil
}

// Patch applies a partial update to an existing service
func (s *Service) Patch(ctx context.Context, cm kai.ClusterManager, patchData map[string]interface{}) (string, error) {
	return retryOnConflict(func() (string, error) { return s.tryPatch(ctx, cm, patchData) })
}

func (s *Service) tryPatch(ctx context.Context, cm kai.ClusterManager, patchData map[string]interface{}) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	service, err := client.CoreV1().Services(s.Namespace).Get(timeoutCtx, s.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get service: %w", err)
	}

	if err := patchService(service, patchData); err != nil {
		return result, err
	}

	updatedService, err := client.CoreV1().Services(s.Namespace).Update(timeoutCtx, service, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to patch service: %w", err)
	}

	result = fmt.Sprintf("Service %q patched successfully in namespace %q", updatedService.Name, updatedService.Namespace)
	return result, nil
}

// applyTo changes service to the values set in s.
func (s *Service) applyTo(service *corev1.Service) error {
	if len(s.Labels) > 0 {
		mergeLabels(&service.Labels, convertToStringMap(s.Labels))
	}
	if len(s.Selector) > 0 {
		service.Spec.Selector = convertToStringMap(s.Selector)
	}
	if s.Type != "" {
		serviceType, err := toServiceType(s.Type)
		if err != nil {
			return err
		}
		service.Spec.Type = serviceType
	}
	if s.SessionAffinity != "" {
		affinity, err := toAffinity(s.SessionAffinity)
		if err != nil {
			return err
		}
		service.Spec.SessionAffinity = affinity
	}
	service.Spec.ClusterIP = cmp.Or(s.ClusterIP, service.Spec.ClusterIP)
	service.Spec.ExternalName = cmp.Or(s.ExternalName, service.Spec.ExternalName)
	if len(s.ExternalIPs) > 0 {
		service.Spec.ExternalIPs = s.ExternalIPs
	}
	return s.applyPorts(service)
}

// applyPorts replaces all ports when s has any.
func (s *Service) applyPorts(service *corev1.Service) error {
	if len(s.Ports) == 0 {
		return nil
	}
	ports := make([]corev1.ServicePort, 0, len(s.Ports))
	for _, port := range s.Ports {
		servicePort, err := toServicePort(port)
		if err != nil {
			return err
		}
		ports = append(ports, servicePort)
	}
	service.Spec.Ports = ports
	return nil
}

// patchService changes only the fields present in patch.
func patchService(service *corev1.Service, patch map[string]interface{}) error {
	if len(patch) == 0 {
		return errors.New("patch is empty")
	}
	for field, value := range patch {
		if err := patchServiceField(service, field, value); err != nil {
			return err
		}
	}
	return nil
}

// patchServiceField refuses what it cannot apply, so that a patch never reports
// success for a field it left alone.
func patchServiceField(service *corev1.Service, field string, value interface{}) error {
	switch field {
	case "labels", "selector":
		values, ok := value.(map[string]interface{})
		if !ok {
			return fmt.Errorf("%s must be an object", field)
		}
		target := &service.Labels
		if field == "selector" {
			target = &service.Spec.Selector
		}
		mergeLabels(target, convertToStringMap(values))
	case "type":
		name, ok := value.(string)
		if !ok {
			return errors.New("type must be a string")
		}
		serviceType, err := toServiceType(name)
		if err != nil {
			return err
		}
		service.Spec.Type = serviceType
	case "externalIPs":
		items, ok := value.([]interface{})
		if !ok {
			return errors.New("externalIPs must be an array")
		}
		ips := make([]string, 0, len(items))
		for _, item := range items {
			ip, ok := item.(string)
			if !ok {
				return errors.New("externalIPs must hold strings")
			}
			ips = append(ips, ip)
		}
		service.Spec.ExternalIPs = ips
	default:
		return fmt.Errorf("cannot patch %q: use labels, selector, type or externalIPs at the top level, or update_service for other fields", field)
	}
	return nil
}

func toServiceType(name string) (corev1.ServiceType, error) {
	switch t := corev1.ServiceType(name); t {
	case corev1.ServiceTypeClusterIP, corev1.ServiceTypeNodePort, corev1.ServiceTypeLoadBalancer, corev1.ServiceTypeExternalName:
		return t, nil
	default:
		return "", fmt.Errorf("invalid service type: %s", name)
	}
}

func toAffinity(name string) (corev1.ServiceAffinity, error) {
	switch a := corev1.ServiceAffinity(name); a {
	case corev1.ServiceAffinityNone, corev1.ServiceAffinityClientIP:
		return a, nil
	default:
		return "", fmt.Errorf("invalid session affinity: %s", name)
	}
}

// toServicePort defaults to TCP and to a target port equal to the port.
func toServicePort(port ServicePort) (corev1.ServicePort, error) {
	servicePort := corev1.ServicePort{
		Name:       port.Name,
		Port:       port.Port,
		NodePort:   port.NodePort,
		Protocol:   corev1.ProtocolTCP,
		TargetPort: intstr.FromInt32(port.Port),
	}
	if port.Protocol != "" {
		protocol, ok := parseProtocol(port.Protocol)
		if !ok {
			return servicePort, fmt.Errorf("invalid protocol: %s", port.Protocol)
		}
		servicePort.Protocol = protocol
	}

	switch v := port.TargetPort.(type) {
	case nil:
	case int32:
		servicePort.TargetPort = intstr.FromInt32(v)
	case int:
		servicePort.TargetPort = intstr.FromInt32(int32(v))
	case float64:
		servicePort.TargetPort = intstr.FromInt32(int32(v))
	case string:
		servicePort.TargetPort = intstr.FromString(v)
	default:
		return servicePort, fmt.Errorf("unsupported targetPort type: %T", v)
	}
	return servicePort, nil
}
