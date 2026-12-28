package cluster

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/basebandit/kai"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
)

type Pod struct {
	Name             string
	Image            string
	Namespace        string
	ContainerName    string
	ContainerPort    string
	ImagePullPolicy  string
	RestartPolicy    string
	ServiceAccount   string
	Command          []interface{}
	Args             []interface{}
	ImagePullSecrets []interface{}
	NodeSelector     map[string]interface{}
	Labels           map[string]interface{}
	Env              map[string]interface{}

	// Page selects which part of a List to return.
	Page kai.Page
}

// Create creates a new pod in the cluster
func (p *Pod) Create(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string

	if p.Image == "" {
		return result, fmt.Errorf("failed to create pod: image cannot be empty")
	}

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	err = checkNamespace(timeoutCtx, client, p.Namespace)
	if err != nil {
		return result, err
	}

	container := corev1.Container{
		Name:    p.ContainerName,
		Image:   p.Image,
		Command: convertToStringSlice(p.Command),
		Args:    convertToStringSlice(p.Args),
		Env:     convertToEnvVars(p.Env),
	}
	if container.Name == "" {
		container.Name = p.Name
	}
	setContainerPort(&container, p.ContainerPort)
	setImagePullPolicy(&container, p.ImagePullPolicy)

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      p.Name,
			Namespace: p.Namespace,
			Labels:    convertToStringMap(p.Labels),
		},
		Spec: corev1.PodSpec{
			Containers:         []corev1.Container{container},
			ServiceAccountName: p.ServiceAccount,
			NodeSelector:       convertToStringMap(p.NodeSelector),
			ImagePullSecrets:   convertToLocalObjectReferences(p.ImagePullSecrets),
		},
	}
	switch policy := corev1.RestartPolicy(p.RestartPolicy); policy {
	case corev1.RestartPolicyAlways, corev1.RestartPolicyOnFailure, corev1.RestartPolicyNever:
		pod.Spec.RestartPolicy = policy
	}

	createdPod, err := client.CoreV1().Pods(p.Namespace).Create(timeoutCtx, pod, metav1.CreateOptions{})
	if err != nil {
		return result, fmt.Errorf("failed to create pod: %w", err)
	}

	result = fmt.Sprintf("Pod %q created successfully in namespace %q", createdPod.Name, createdPod.Namespace)
	return result, nil
}

func (p *Pod) Get(ctx context.Context, cm kai.ClusterManager) (string, error) {
	var result string
	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, err
	}

	err = checkNamespace(ctx, client, p.Namespace)
	if err != nil {
		return result, err
	}

	var pod *corev1.Pod
	err = retry.OnError(retry.DefaultRetry, isTransient, func() error {
		var getErr error
		pod, getErr = client.CoreV1().Pods(p.Namespace).Get(ctx, p.Name, metav1.GetOptions{})
		return getErr
	})

	if err != nil {
		if apierrors.IsNotFound(err) {
			return result, fmt.Errorf("pod '%s' not found in namespace '%s'", p.Name, p.Namespace)
		}
		return result, fmt.Errorf("failed to get pod '%s' in namespace '%s': %w", p.Name, p.Namespace, err)
	}

	return formatPod(pod), nil
}

func (p *Pod) List(ctx context.Context, cm kai.ClusterManager, limit int64, labelSelector, fieldSelector string) (string, error) {
	var result string
	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error getting client: %w", err)
	}

	page := p.Page
	if limit > 0 {
		page.Limit = limit
	}
	listOptions := pageOptions(page, metav1.ListOptions{
		LabelSelector: labelSelector,
		FieldSelector: fieldSelector,
	})

	timeoutCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var pods *corev1.PodList
	var resultText string
	var listErr error
	var allNamespaces bool

	if p.Namespace == "" {
		allNamespaces = true
	}

	if allNamespaces {
		pods, listErr = client.CoreV1().Pods("").List(timeoutCtx, listOptions)
		resultText = "Pods across all namespaces:\n"
	} else {
		err = checkNamespace(timeoutCtx, client, p.Namespace)
		if err != nil {
			return result, err
		}

		pods, listErr = client.CoreV1().Pods(p.Namespace).List(timeoutCtx, listOptions)
		resultText = fmt.Sprintf("Pods in namespace '%s':\n", p.Namespace)
	}

	if listErr != nil {
		return result, fmt.Errorf("failed to list pods: %v", listErr)
	}

	if len(pods.Items) == 0 {
		if labelSelector != "" || fieldSelector != "" {
			return "No pods found matching the specified selectors", nil
		}
		return "No pods found", nil
	}

	return formatPodList(pods, allNamespaces, limit, resultText) + moreResults(pods), nil
}

func (p *Pod) Delete(ctx context.Context, cm kai.ClusterManager, force bool) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	err = checkNamespace(timeoutCtx, client, p.Namespace)
	if err != nil {
		return result, err
	}

	deleteOptions := metav1.DeleteOptions{}
	if force {
		gracePeriod := int64(0)
		deleteOptions.GracePeriodSeconds = &gracePeriod
	}

	err = client.CoreV1().Pods(p.Namespace).Delete(timeoutCtx, p.Name, deleteOptions)
	if err != nil {
		return result, fmt.Errorf("failed to delete pod %q in namespace %q: %w", p.Name, p.Namespace, err)
	}

	return fmt.Sprintf("Successfully delete pod %q in namespace %q", p.Name, p.Namespace), nil
}

func (p *Pod) StreamLogs(ctx context.Context, cm kai.ClusterManager, tailLines int64, previous bool, since *time.Duration) (string, error) {
	var result string

	client, err := cm.GetCurrentClient()
	if err != nil {
		return result, fmt.Errorf("error: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	err = checkNamespace(timeoutCtx, client, p.Namespace)
	if err != nil {
		return result, err
	}

	pod, err := client.CoreV1().Pods(p.Namespace).Get(timeoutCtx, p.Name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return result, fmt.Errorf("pod '%s' not found in namespace '%s'", p.Name, p.Namespace)
		}
		return result, fmt.Errorf("failed to get pod '%s' in namespace '%s': %w", p.Name, p.Namespace, err)
	}

	if pod.Status.Phase != corev1.PodRunning && pod.Status.Phase != corev1.PodSucceeded && !previous {
		return result, fmt.Errorf("pod '%s' is in '%s' state. Logs may not be available. Use previous=true for crashed containers",
			p.Name, pod.Status.Phase)
	}

	if err := p.selectContainer(pod); err != nil {
		return result, err
	}

	logOptions := &corev1.PodLogOptions{
		Container: p.ContainerName,
		Previous:  previous,
		Follow:    false, // We don't want to follow logs in this context
	}

	maxSize := maxLogBytes
	defaulted := tailLines <= 0
	if defaulted {
		tailLines, maxSize = defaultLogLines, defaultLogBytes
	}
	logOptions.TailLines = &tailLines

	if since != nil {
		logOptions.SinceSeconds = ptr(int64(since.Seconds()))
	}

	logs, truncated, err := p.readLogs(timeoutCtx, client, logOptions, maxSize)
	if err != nil {
		return result, err
	}

	if len(logs) == 0 {
		kind := "logs"
		if previous {
			kind = "previous logs"
		}
		return result, fmt.Errorf("no %s found for container '%s' in pod '%s'", kind, p.ContainerName, p.Name)
	}

	options := describeLogOptions(tailLines, previous, since)
	result = fmt.Sprintf("Logs from container '%s' in pod '%s/%s' (%s):\n\n%s", p.ContainerName, p.Namespace, p.Name, options, logs)
	lines := int64(bytes.Count(logs, []byte("\n")))
	return result + logNote(truncated, defaulted, lines >= tailLines, tailLines, maxSize/1024), nil
}

func (p *Pod) readLogs(ctx context.Context, client kubernetes.Interface, options *corev1.PodLogOptions, limit int) ([]byte, bool, error) {
	var stream io.ReadCloser
	err := retry.OnError(retry.DefaultRetry, isTransient, func() error {
		var err error
		stream, err = client.CoreV1().Pods(p.Namespace).GetLogs(p.Name, options).Stream(ctx)
		return err
	})
	if err != nil {
		return nil, false, fmt.Errorf("failed to stream logs: %w", err)
	}
	defer func() { _ = stream.Close() }()

	logs, truncated, err := readEnd(stream, limit)
	if err != nil {
		return nil, false, fmt.Errorf("failed to read logs: %w", err)
	}
	return logs, truncated, nil
}

func describeLogOptions(tailLines int64, previous bool, since *time.Duration) string {
	options := fmt.Sprintf("tail=%d", tailLines)
	if previous {
		options = "previous=true, " + options
	}
	if since != nil {
		options += fmt.Sprintf(", since=%s", since)
	}
	return options
}

// logNote says what was left out and how to get it.
func logNote(truncated, defaulted, more bool, lines int64, kb int) string {
	switch {
	case truncated && defaulted:
		return fmt.Sprintf("\n\n[Older output truncated, showing the last %d KB. Set tail for more, or since for a time range.]", kb)
	case truncated:
		return fmt.Sprintf("\n\n[Older output truncated, showing the last %d KB. Lower tail, or set since for a time range.]", kb)
	case defaulted && more:
		return fmt.Sprintf("\n\n[Showing the latest %d lines. Set tail for more.]", lines)
	default:
		return ""
	}
}

// selectContainer defaults to the first container of pod.
func (p *Pod) selectContainer(pod *corev1.Pod) error {
	if len(pod.Spec.Containers) == 0 {
		return fmt.Errorf("no containers found in pod '%s'", p.Name)
	}
	if p.ContainerName == "" {
		p.ContainerName = pod.Spec.Containers[0].Name
	}

	names := make([]string, 0, len(pod.Spec.Containers))
	for _, container := range pod.Spec.Containers {
		names = append(names, container.Name)
	}
	if !slices.Contains(names, p.ContainerName) {
		return fmt.Errorf("container '%s' not found in pod '%s'. Available containers: %s",
			p.ContainerName, p.Name, strings.Join(names, ", "))
	}
	return nil
}

// Logs go into a model's context window, so a call without tail returns little.
const (
	defaultLogLines int64 = 100
	defaultLogBytes       = 16 * 1024
	maxLogBytes           = 100 * 1024
)

// readEnd returns the last limit bytes of r, starting at a full line, and whether
// it left anything out.
func readEnd(r io.Reader, limit int) ([]byte, bool, error) {
	var end []byte
	truncated := false
	chunk := make([]byte, 32*1024)
	for {
		n, err := r.Read(chunk)
		end = append(end, chunk[:n]...)
		if extra := len(end) - limit; extra > 0 {
			end = append(end[:0], end[extra:]...)
			truncated = true
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, err
		}
	}
	if truncated {
		if i := bytes.IndexByte(end, '\n'); i >= 0 && i < len(end)-1 {
			end = end[i+1:]
		}
	}
	return end, truncated, nil
}
