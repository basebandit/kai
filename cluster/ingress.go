package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/basebandit/kai"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
)

// Ingress represents a Kubernetes Ingress resource.
type Ingress struct {
	Name             string
	Namespace        string
	IngressClassName string
	Labels           map[string]interface{}
	Annotations      map[string]interface{}
	Rules            []kai.IngressRule
	TLS              []kai.IngressTLS
	DefaultBackend   *kai.IngressBackend

	// Page selects which part of a List to return.
	Page kai.Page
}

// Create creates a new Ingress in the specified namespace.
func (i *Ingress) Create(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	if err := i.validate(); err != nil {
		slog.Warn("invalid Ingress input",
			slog.String("name", i.Name),
			slog.String("namespace", i.Namespace),
			slog.String("error", err.Error()),
		)
		return result, err
	}

	slog.Debug("Ingress create requested",
		slog.String("name", i.Name),
		slog.String("namespace", i.Namespace),
	)

	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for Ingress create",
			slog.String("name", i.Name),
			slog.String("namespace", i.Namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	err = checkNamespace(timeoutCtx, client, i.Namespace)
	if err != nil {
		slog.Warn("namespace check failed for Ingress create",
			slog.String("name", i.Name),
			slog.String("namespace", i.Namespace),
			slog.String("error", err.Error()),
		)
		return result, err
	}

	ingress := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      i.Name,
			Namespace: i.Namespace,
		},
		Spec: networkingv1.IngressSpec{},
	}

	if i.Labels != nil {
		ingress.ObjectMeta.Labels = convertToStringMap(i.Labels)
	}

	if i.Annotations != nil {
		ingress.ObjectMeta.Annotations = convertToStringMap(i.Annotations)
	}

	if i.IngressClassName != "" {
		ingress.Spec.IngressClassName = &i.IngressClassName
	}

	// Set default backend if specified
	if i.DefaultBackend != nil {
		backend, err := i.createIngressBackend(i.DefaultBackend)
		if err != nil {
			return result, err
		}
		ingress.Spec.DefaultBackend = backend
	}

	if len(i.Rules) > 0 {
		rules, err := i.toRules()
		if err != nil {
			return result, err
		}
		ingress.Spec.Rules = rules
	}

	if len(i.TLS) > 0 {
		ingress.Spec.TLS = i.toTLS()
	}

	createdIngress, err := client.NetworkingV1().Ingresses(i.Namespace).Create(timeoutCtx, ingress, metav1.CreateOptions{})
	if err != nil {
		slog.Warn("failed to create Ingress",
			slog.String("name", i.Name),
			slog.String("namespace", i.Namespace),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to create Ingress: %w", err)
	}

	slog.Info("Ingress created",
		slog.String("name", createdIngress.Name),
		slog.String("namespace", createdIngress.Namespace),
	)

	result = fmt.Sprintf("Ingress %q created successfully in namespace %q", createdIngress.Name, createdIngress.Namespace)
	if i.IngressClassName != "" {
		result += fmt.Sprintf(" (Class: %s)", i.IngressClassName)
	}

	return result, nil
}

// Get retrieves an Ingress by name from the specified namespace.
func (i *Ingress) Get(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	var ingress *networkingv1.Ingress
	err = retry.OnError(retry.DefaultRetry, isTransient, func() error {
		var getErr error
		ingress, getErr = client.NetworkingV1().Ingresses(i.Namespace).Get(ctx, i.Name, metav1.GetOptions{})
		return getErr
	})

	if err != nil {
		if apierrors.IsNotFound(err) {
			return result, fmt.Errorf("Ingress %q not found in namespace %q", i.Name, i.Namespace)
		}
		return result, fmt.Errorf("failed to get Ingress %q: %w", i.Name, err)
	}

	return formatIngress(ingress), nil
}

// List retrieves all Ingresses matching the specified criteria.
func (i *Ingress) List(ctx context.Context, cm kai.ClusterManager, allNamespaces bool, labelSelector string) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	listOptions := pageOptions(i.Page, metav1.ListOptions{
		LabelSelector: labelSelector,
	})

	timeoutCtx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()

	var ingresses *networkingv1.IngressList
	if allNamespaces {
		ingresses, err = client.NetworkingV1().Ingresses("").List(timeoutCtx, listOptions)
	} else {
		ingresses, err = client.NetworkingV1().Ingresses(i.Namespace).List(timeoutCtx, listOptions)
	}

	if err != nil {
		return result, fmt.Errorf("failed to list Ingresses: %w", err)
	}

	if len(ingresses.Items) == 0 {
		if labelSelector != "" {
			return "No Ingresses found matching the specified label selector", nil
		}
		if allNamespaces {
			return "No Ingresses found in any namespace", nil
		}
		return fmt.Sprintf("No Ingresses found in namespace %q", i.Namespace), nil
	}

	return formatIngressList(ingresses, allNamespaces) + moreResults(ingresses), nil
}

// Update updates an existing Ingress in the specified namespace.
func (i *Ingress) Update(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return i.tryUpdate(ctx, cm) })
}

func (i *Ingress) tryUpdate(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	if i.Name == "" {
		return result, errors.New("Ingress name is required for update")
	}

	if i.Namespace == "" {
		return result, errors.New("namespace is required for update")
	}

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	// Get the existing ingress
	existingIngress, err := client.NetworkingV1().Ingresses(i.Namespace).Get(timeoutCtx, i.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("Ingress %q not found in namespace %q: %w", i.Name, i.Namespace, err)
	}

	if err := i.applyTo(existingIngress); err != nil {
		return result, err
	}

	updatedIngress, err := client.NetworkingV1().Ingresses(i.Namespace).Update(timeoutCtx, existingIngress, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to update Ingress: %w", err)
	}

	result = fmt.Sprintf("Ingress %q updated successfully in namespace %q", updatedIngress.Name, updatedIngress.Namespace)
	return result, nil
}

// Delete removes an Ingress by name from the specified namespace.
func (i *Ingress) Delete(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	if i.Name == "" {
		return result, errors.New("Ingress name is required for deletion")
	}

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	err = client.NetworkingV1().Ingresses(i.Namespace).Delete(timeoutCtx, i.Name, metav1.DeleteOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to delete Ingress %q: %w", i.Name, err)
	}

	result = fmt.Sprintf("Ingress %q deleted successfully from namespace %q", i.Name, i.Namespace)
	return result, nil
}

func (i *Ingress) validate() error {
	if i.Name == "" {
		return errors.New("Ingress name is required")
	}
	if i.Namespace == "" {
		return errors.New("namespace is required")
	}

	// Validate rules
	for idx, rule := range i.Rules {
		for pathIdx, path := range rule.Paths {
			if path.ServiceName == "" {
				return fmt.Errorf("rule %d, path %d: service name is required", idx, pathIdx)
			}
			if path.ServicePort == nil {
				return fmt.Errorf("rule %d, path %d: service port is required", idx, pathIdx)
			}
		}
	}

	return nil
}

// applyTo changes ingress to the values set in i.
func (i *Ingress) applyTo(ingress *networkingv1.Ingress) error {
	if i.IngressClassName != "" {
		ingress.Spec.IngressClassName = &i.IngressClassName
	}
	if i.Labels != nil {
		mergeLabels(&ingress.Labels, convertToStringMap(i.Labels))
	}
	if i.Annotations != nil {
		mergeLabels(&ingress.Annotations, convertToStringMap(i.Annotations))
	}
	if len(i.Rules) > 0 {
		rules, err := i.toRules()
		if err != nil {
			return err
		}
		ingress.Spec.Rules = rules
	}
	if i.DefaultBackend != nil {
		backend, err := i.createIngressBackend(i.DefaultBackend)
		if err != nil {
			return err
		}
		ingress.Spec.DefaultBackend = backend
	}
	if len(i.TLS) > 0 {
		ingress.Spec.TLS = i.toTLS()
	}
	return nil
}

func (i *Ingress) toRules() ([]networkingv1.IngressRule, error) {
	rules := make([]networkingv1.IngressRule, 0, len(i.Rules))
	for _, rule := range i.Rules {
		ingressRule := networkingv1.IngressRule{Host: rule.Host}
		if len(rule.Paths) > 0 {
			ingressRule.HTTP = &networkingv1.HTTPIngressRuleValue{}
		}
		for _, path := range rule.Paths {
			pathType, err := toPathType(path.PathType)
			if err != nil {
				return nil, err
			}
			backend, err := i.createIngressBackend(&kai.IngressBackend{
				ServiceName: path.ServiceName,
				ServicePort: path.ServicePort,
			})
			if err != nil {
				return nil, err
			}
			ingressRule.HTTP.Paths = append(ingressRule.HTTP.Paths, networkingv1.HTTPIngressPath{
				Path:     path.Path,
				PathType: &pathType,
				Backend:  *backend,
			})
		}
		rules = append(rules, ingressRule)
	}
	return rules, nil
}

// toPathType defaults to Prefix.
func toPathType(name string) (networkingv1.PathType, error) {
	switch t := networkingv1.PathType(name); t {
	case "":
		return networkingv1.PathTypePrefix, nil
	case networkingv1.PathTypeExact, networkingv1.PathTypePrefix, networkingv1.PathTypeImplementationSpecific:
		return t, nil
	default:
		return "", fmt.Errorf("invalid path type: %s", name)
	}
}

func (i *Ingress) toTLS() []networkingv1.IngressTLS {
	configs := make([]networkingv1.IngressTLS, 0, len(i.TLS))
	for _, tls := range i.TLS {
		configs = append(configs, networkingv1.IngressTLS{Hosts: tls.Hosts, SecretName: tls.SecretName})
	}
	return configs
}

func (i *Ingress) createIngressBackend(backend *kai.IngressBackend) (*networkingv1.IngressBackend, error) {
	if backend.ServiceName == "" {
		return nil, errors.New("service name is required for backend")
	}

	ingressBackend := &networkingv1.IngressBackend{
		Service: &networkingv1.IngressServiceBackend{
			Name: backend.ServiceName,
		},
	}

	switch v := backend.ServicePort.(type) {
	case int:
		ingressBackend.Service.Port = networkingv1.ServiceBackendPort{
			Number: int32(v),
		}
	case int32:
		ingressBackend.Service.Port = networkingv1.ServiceBackendPort{
			Number: v,
		}
	case float64:
		ingressBackend.Service.Port = networkingv1.ServiceBackendPort{
			Number: int32(v),
		}
	case string:
		ingressBackend.Service.Port = networkingv1.ServiceBackendPort{
			Name: v,
		}
	default:
		return nil, fmt.Errorf("unsupported service port type: %T", v)
	}

	return ingressBackend, nil
}
