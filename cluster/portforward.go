package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
	"k8s.io/streaming/pkg/httpstream"
)

// PortForwardSession represents an active port forwarding session
type PortForwardSession struct {
	ID         string
	Namespace  string
	Target     string
	TargetType string
	LocalPort  int
	RemotePort int
	PodName    string
	stopChan   chan struct{}
}

// StartPortForward initiates a port forwarding session
func (cm *Manager) StartPortForward(
	ctx context.Context,
	namespace, targetType, targetName string,
	localPort, remotePort int,
) (*PortForwardSession, error) {
	config, client, err := cm.currentConfigAndClient()
	if err != nil {
		return nil, err
	}

	if namespace == "" {
		namespace = cm.GetCurrentNamespace()
	}

	podName := targetName
	if targetType == "service" {
		podName, err = runningPodForService(ctx, client, namespace, targetName)
		if err != nil {
			return nil, err
		}
	}

	if _, err := client.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{}); err != nil {
		return nil, fmt.Errorf("pod %q not found in namespace %q: %w", podName, namespace, err)
	}

	dialer, err := portForwardDialer(config, namespace, podName)
	if err != nil {
		return nil, err
	}

	stopChan := make(chan struct{})
	readyChan := make(chan struct{})
	ports := []string{fmt.Sprintf("%d:%d", localPort, remotePort)}

	fw, err := portforward.NewForStreaming(dialer, ports, stopChan, readyChan, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create port forwarder: %w", err)
	}

	done := make(chan error, 1)
	go func() { done <- fw.ForwardPorts() }()

	select {
	case <-readyChan:
	case err := <-done:
		if err == nil {
			err = errors.New("forwarder stopped before it was ready")
		}
		return nil, fmt.Errorf("failed to forward ports: %w", err)
	case <-ctx.Done():
		close(stopChan)
		return nil, ctx.Err()
	}

	if forwarded, err := fw.GetPorts(); err == nil && len(forwarded) > 0 {
		localPort = int(forwarded[0].Local)
	}

	session := cm.addPortForward(&PortForwardSession{
		Namespace:  namespace,
		Target:     targetName,
		TargetType: targetType,
		LocalPort:  localPort,
		RemotePort: remotePort,
		PodName:    podName,
		stopChan:   stopChan,
	})

	// Drop the session once forwarding ends, whether stopped or disconnected.
	go func() {
		err := <-done
		cm.pfMu.Lock()
		delete(cm.pfSessions, session.ID)
		cm.pfMu.Unlock()
		if err != nil {
			slog.Warn("port forward ended",
				slog.String("session_id", session.ID),
				slog.String("error", err.Error()),
			)
		}
	}()

	slog.Info("port forward started",
		slog.String("session_id", session.ID),
		slog.String("namespace", namespace),
		slog.String("target_type", targetType),
		slog.String("target", targetName),
		slog.String("pod", podName),
		slog.Int("local_port", session.LocalPort),
		slog.Int("remote_port", remotePort),
	)

	return session, nil
}

// StopPortForward stops a port forwarding session
func (cm *Manager) StopPortForward(sessionID string) error {
	cm.pfMu.Lock()
	defer cm.pfMu.Unlock()

	session, exists := cm.pfSessions[sessionID]
	if !exists {
		slog.Debug("port forward session not found", slog.String("session_id", sessionID))
		return fmt.Errorf("port forward session %q not found", sessionID)
	}

	close(session.stopChan)
	delete(cm.pfSessions, sessionID)

	slog.Info("port forward stopped",
		slog.String("session_id", sessionID),
		slog.String("target", session.Target),
	)

	return nil
}

// StopAllPortForwards stops every session, for use at shutdown.
func (cm *Manager) StopAllPortForwards() {
	cm.pfMu.Lock()
	defer cm.pfMu.Unlock()

	for id, session := range cm.pfSessions {
		close(session.stopChan)
		delete(cm.pfSessions, id)
	}
}

// ListPortForwards returns all active port forwarding sessions
func (cm *Manager) ListPortForwards() []*PortForwardSession {
	cm.pfMu.RLock()
	defer cm.pfMu.RUnlock()

	sessions := make([]*PortForwardSession, 0, len(cm.pfSessions))
	for _, session := range cm.pfSessions {
		sessions = append(sessions, session)
	}
	return sessions
}

// addPortForward assigns the session an ID and records it.
func (cm *Manager) addPortForward(session *PortForwardSession) *PortForwardSession {
	cm.pfMu.Lock()
	defer cm.pfMu.Unlock()

	cm.pfCounter++
	session.ID = fmt.Sprintf("pf-%d", cm.pfCounter)
	cm.pfSessions[session.ID] = session
	return session
}

// currentConfigAndClient returns the active context's config and client from a
// single snapshot, so a concurrent context switch cannot mix two clusters.
func (cm *Manager) currentConfigAndClient() (*rest.Config, kubernetes.Interface, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	config, exists := cm.restConfigs[cm.currentContext]
	if !exists {
		return nil, nil, fmt.Errorf("config not found for context %s", cm.currentContext)
	}
	client, exists := cm.clients[cm.currentContext]
	if !exists {
		return nil, nil, fmt.Errorf("client not found for context %s", cm.currentContext)
	}
	return config, client, nil
}

// runningPodForService picks a running pod selected by the named service, a
// ready one if possible.
func runningPodForService(ctx context.Context, client kubernetes.Interface, namespace, name string) (string, error) {
	svc, err := client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("service %q not found: %w", name, err)
	}
	if len(svc.Spec.Selector) == 0 {
		return "", fmt.Errorf("service %q has no selector", name)
	}

	pods, err := client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String(),
	})
	if err != nil {
		return "", fmt.Errorf("failed to list pods: %w", err)
	}
	if len(pods.Items) == 0 {
		return "", fmt.Errorf("no pods found for service %q", name)
	}

	running := ""
	for i := range pods.Items {
		pod := &pods.Items[i]
		// A pod that is shutting down still reports the phase Running.
		if pod.Status.Phase != corev1.PodRunning || pod.DeletionTimestamp != nil {
			continue
		}
		if isPodReady(pod) {
			return pod.Name, nil
		}
		if running == "" {
			running = pod.Name
		}
	}
	if running == "" {
		return "", fmt.Errorf("no running pods found for service %q", name)
	}
	return running, nil
}

func isPodReady(pod *corev1.Pod) bool {
	return slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
	})
}

// portForwardDialer tunnels over WebSocket, which proxies and load balancers
// handle better, and falls back to SPDY for API servers that lack it.
func portForwardDialer(config *rest.Config, namespace, podName string) (httpstream.Dialer, error) {
	client, err := rest.HTTPClientFor(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP client: %w", err)
	}
	restClient, err := corev1client.NewForConfigAndClient(config, client)
	if err != nil {
		return nil, fmt.Errorf("failed to create REST client: %w", err)
	}
	reqURL := restClient.RESTClient().Post().
		Resource("pods").Namespace(namespace).Name(podName).SubResource("portforward").URL()

	webSocketDialer, err := portforward.NewSPDYOverWebsocketDialerForStreaming(reqURL, config)
	if err != nil {
		return nil, fmt.Errorf("failed to create WebSocket dialer: %w", err)
	}

	transport, upgrader, err := spdy.RoundTripperFor(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create round tripper: %w", err)
	}
	spdyDialer := spdy.NewDialerForStreaming(upgrader, &http.Client{Transport: transport}, http.MethodPost, reqURL)

	return portforward.NewFallbackDialerForStreaming(webSocketDialer, spdyDialer, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	}), nil
}
