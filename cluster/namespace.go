package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/basebandit/kai"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/util/retry"
)

type Namespace struct {
	Name        string
	Labels      map[string]interface{}
	Annotations map[string]interface{}

	// Page selects which part of a List to return.
	Page kai.Page
}

const (
	defaultTimeout = 30 * time.Second
	listTimeout    = 20 * time.Second
)

func (n *Namespace) Create(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	if err := n.validate(); err != nil {
		slog.Warn("invalid namespace input",
			slog.String("name", n.Name),
			slog.String("error", err.Error()),
		)
		return result, err
	}

	slog.Debug("namespace create requested",
		slog.String("name", n.Name),
	)

	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for namespace create",
			slog.String("name", n.Name),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	namespace := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: n.Name,
		},
	}

	if n.Labels != nil {
		labels := convertToStringMap(n.Labels)
		if len(labels) > 0 {
			namespace.ObjectMeta.Labels = labels
		}
	}

	if n.Annotations != nil {
		annotations := convertToStringMap(n.Annotations)
		if len(annotations) > 0 {
			namespace.ObjectMeta.Annotations = annotations
		}
	}

	createdNamespace, err := client.CoreV1().Namespaces().Create(timeoutCtx, namespace, metav1.CreateOptions{})
	if err != nil {
		slog.Warn("failed to create namespace",
			slog.String("name", n.Name),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to create namespace: %w", err)
	}

	slog.Info("namespace created",
		slog.String("name", createdNamespace.Name),
	)

	result = fmt.Sprintf("Namespace %q created successfully", createdNamespace.Name)
	return result, nil
}

func (n *Namespace) Get(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	slog.Debug("namespace get requested",
		slog.String("name", n.Name),
	)
	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for namespace get",
			slog.String("name", n.Name),
			slog.String("error", err.Error()),
		)
		return result, err
	}

	var namespace *corev1.Namespace
	err = retry.OnError(retry.DefaultRetry, isTransient, func() error {
		var getErr error
		namespace, getErr = client.CoreV1().Namespaces().Get(ctx, n.Name, metav1.GetOptions{})
		return getErr
	})

	if err != nil {
		if apierrors.IsNotFound(err) {
			slog.Warn("namespace not found",
				slog.String("name", n.Name),
				slog.String("error", err.Error()),
			)
			return result, fmt.Errorf("namespace '%s' not found", n.Name)
		}
		slog.Warn("failed to get namespace",
			slog.String("name", n.Name),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to get namespace '%s': %w", n.Name, err)
	}

	return formatNamespace(namespace), nil
}

func (n *Namespace) List(ctx context.Context, cm kai.ClusterManager, labelSelector string) (string, error) {
	var result string

	slog.Debug("namespace list requested",
		slog.String("label_selector", labelSelector),
	)
	client, err := cm.GetCurrentClient()
	if err != nil {
		slog.Warn("failed to get client for namespace list",
			slog.String("label_selector", labelSelector),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("error getting client: %w", err)
	}

	listOptions := pageOptions(n.Page, metav1.ListOptions{
		LabelSelector: labelSelector,
	})

	timeoutCtx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()

	namespaces, err := client.CoreV1().Namespaces().List(timeoutCtx, listOptions)
	if err != nil {
		slog.Warn("failed to list namespaces",
			slog.String("label_selector", labelSelector),
			slog.String("error", err.Error()),
		)
		return result, fmt.Errorf("failed to list namespaces: %w", err)
	}

	if len(namespaces.Items) == 0 {
		if labelSelector != "" {
			return "No namespaces found matching the specified selectors", nil
		}
		return "No namespaces found", nil
	}

	return formatNamespaceList(namespaces, labelSelector) + moreResults(namespaces), nil
}

// Delete deletes the namespace n.Name, or else every namespace with n.Labels.
func (n *Namespace) Delete(ctx context.Context, cm kai.ClusterManager) (string, error) {
	client, err := cm.GetCurrentClient()
	if err != nil {
		return "", fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	namespaces := client.CoreV1().Namespaces()
	remove := func(name string) error {
		err := namespaces.Delete(timeoutCtx, name, metav1.DeleteOptions{})
		if err == nil {
			slog.Info("namespace deleted", slog.String("name", name))
		}
		return err
	}

	if n.Name != "" {
		if err := remove(n.Name); err != nil {
			return "", fmt.Errorf("failed to delete namespace %q: %w", n.Name, err)
		}
		return fmt.Sprintf("Namespace %q deleted successfully", n.Name), nil
	}
	if len(n.Labels) == 0 {
		return "", errors.New("either namespace name or label selector must be provided")
	}

	selector := labels.Set(convertToStringMap(n.Labels)).String()
	list, err := namespaces.List(timeoutCtx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return "", fmt.Errorf("failed to list namespaces with label selector %q: %w", selector, err)
	}
	if len(list.Items) == 0 {
		return "", fmt.Errorf("no namespaces found with label selector %q", selector)
	}

	names := make([]string, 0, len(list.Items))
	for _, namespace := range list.Items {
		names = append(names, namespace.Name)
	}
	return deleteEach(names, fmt.Sprintf("namespaces with label selector %q", selector), remove)
}

// Update updates an existing namespace
func (n *Namespace) Update(ctx context.Context, cm kai.ClusterManager) (string, error) {
	return retryOnConflict(func() (string, error) { return n.tryUpdate(ctx, cm) })
}

func (n *Namespace) tryUpdate(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	namespace, err := client.CoreV1().Namespaces().Get(timeoutCtx, n.Name, metav1.GetOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to get namespace: %w", err)
	}

	if len(n.Labels) > 0 {
		if namespace.Labels == nil {
			namespace.Labels = make(map[string]string)
		}
		for k, v := range convertToStringMap(n.Labels) {
			namespace.Labels[k] = v
		}
	}

	if len(n.Annotations) > 0 {
		if namespace.Annotations == nil {
			namespace.Annotations = make(map[string]string)
		}
		for k, v := range convertToStringMap(n.Annotations) {
			namespace.Annotations[k] = v
		}
	}

	updatedNamespace, err := client.CoreV1().Namespaces().Update(timeoutCtx, namespace, metav1.UpdateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to update namespace: %w", err)
	}

	result = fmt.Sprintf("Namespace %q updated successfully", updatedNamespace.Name)
	return result, nil
}

func (n *Namespace) validate() error {
	if n.Name == "" {
		return errors.New("namespace name is required")
	}
	return nil
}
