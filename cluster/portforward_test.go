package cluster

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/streaming/pkg/httpstream"
	"k8s.io/streaming/pkg/httpstream/spdy"
)

// newPortForwardServer accepts SPDY port-forwards and echoes what it receives.
// It drops the tunnel when disconnect is closed.
func newPortForwardServer(t *testing.T, disconnect <-chan struct{}) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := httpstream.Handshake(r, w, []string{portforward.PortForwardProtocolV1Name}); err != nil {
			return
		}
		conn := spdy.NewResponseUpgrader().UpgradeResponse(w, r, func(s httpstream.Stream, _ <-chan struct{}) error {
			go func() {
				if s.Headers().Get(corev1.StreamType) == corev1.StreamTypeData {
					_, _ = io.Copy(s, s)
				}
				_ = s.Close()
			}()
			return nil
		})
		if conn == nil {
			return
		}
		select {
		case <-conn.CloseChan():
		case <-disconnect:
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newPortForwardManager(host string, client kubernetes.Interface) *Manager {
	cm := New()
	cm.currentContext = testContext
	cm.restConfigs[testContext] = &rest.Config{Host: host}
	cm.clients[testContext] = client
	return cm
}

func testPod(name string, phase corev1.PodPhase) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: defaultNamespace, Labels: map[string]string{"app": "web"}},
		Status:     corev1.PodStatus{Phase: phase},
	}
}

func testService(selector map[string]string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: defaultNamespace},
		Spec:       corev1.ServiceSpec{Selector: selector},
	}
}

func TestPortForwardSession(t *testing.T) {
	srv := newPortForwardServer(t, nil)
	cm := newPortForwardManager(srv.URL, fake.NewClientset(
		testService(map[string]string{"app": "web"}),
		testPod("web-0", corev1.PodPending),
		testPod("web-1", corev1.PodRunning),
	))

	session, err := cm.StartPortForward(t.Context(), "", "service", "web", 0, 80)
	require.NoError(t, err)
	assert.Equal(t, "web-1", session.PodName)
	assert.NotZero(t, session.LocalPort)
	require.Len(t, cm.ListPortForwards(), 1)

	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", session.LocalPort))
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	_, err = conn.Write([]byte("ping"))
	require.NoError(t, err)
	got := make([]byte, 4)
	_, err = io.ReadFull(conn, got)
	require.NoError(t, err)
	assert.Equal(t, "ping", string(got))

	require.NoError(t, cm.StopPortForward(session.ID))
	assert.Empty(t, cm.ListPortForwards())
	require.Error(t, cm.StopPortForward(session.ID))
}

func TestPortForwardSessionEndsWithConnection(t *testing.T) {
	disconnect := make(chan struct{})
	srv := newPortForwardServer(t, disconnect)
	cm := newPortForwardManager(srv.URL, fake.NewClientset(testPod("web", corev1.PodRunning)))

	_, err := cm.StartPortForward(t.Context(), defaultNamespace, "pod", "web", 0, 80)
	require.NoError(t, err)

	close(disconnect)
	assert.Eventually(t, func() bool { return len(cm.ListPortForwards()) == 0 }, 5*time.Second, 10*time.Millisecond)
}

func TestPortForwardTargetErrors(t *testing.T) {
	selector := map[string]string{"app": "web"}
	tests := map[string]struct {
		client     kubernetes.Interface
		targetType string
		want       string
	}{
		"missing pod":     {fake.NewClientset(), "pod", `pod "web" not found`},
		"missing service": {fake.NewClientset(), "service", `service "web" not found`},
		"no selector":     {fake.NewClientset(testService(nil)), "service", "has no selector"},
		"no pods":         {fake.NewClientset(testService(selector)), "service", "no pods found"},
		"no running pods": {fake.NewClientset(testService(selector), testPod("web-0", corev1.PodPending)), "service", "no running pods"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cm := newPortForwardManager("http://127.0.0.1:1", tt.client)
			_, err := cm.StartPortForward(t.Context(), defaultNamespace, tt.targetType, "web", 0, 80)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestPortForwardPicksUsablePod(t *testing.T) {
	labels := map[string]string{"app": "web"}
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: testNamespace},
		Spec:       corev1.ServiceSpec{Selector: labels},
	}
	pod := func(name string, ready corev1.ConditionStatus) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace, Labels: labels},
			Status: corev1.PodStatus{
				Phase:      corev1.PodRunning,
				Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: ready}},
			},
		}
	}
	terminating := pod("a-terminating", corev1.ConditionTrue)
	now := metav1.Now()
	terminating.DeletionTimestamp, terminating.Finalizers = &now, []string{"test/keep"}
	starting := pod("b-starting", corev1.ConditionFalse)

	client := fake.NewClientset(service, terminating, starting, pod("c-ready", corev1.ConditionTrue))
	got, err := runningPodForService(t.Context(), client, testNamespace, "web")
	require.NoError(t, err)
	assert.Equal(t, "c-ready", got)

	got, err = runningPodForService(t.Context(), fake.NewClientset(service, terminating, starting), testNamespace, "web")
	require.NoError(t, err)
	assert.Equal(t, "b-starting", got, "a running pod will do when none is ready")

	_, err = runningPodForService(t.Context(), fake.NewClientset(service, terminating), testNamespace, "web")
	assert.Error(t, err)
}
