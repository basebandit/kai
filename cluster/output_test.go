package cluster

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/basebandit/kai/testmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

// logsFrom reads the logs of a pod from an API server that serves logs, and
// returns the result with the tailLines the server was asked for.
func logsFrom(t *testing.T, logs string, tail int64) (string, string) {
	t.Helper()
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/log") {
			asked = r.URL.Query().Get("tailLines")
			_, _ = w.Write([]byte(logs))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"metadata":{"name":"web"},"spec":{"containers":[{"name":"web"}]},"status":{"phase":"Running"}}`)
	}))
	t.Cleanup(server.Close)
	client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	require.NoError(t, err)
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentClient").Return(client, nil)

	out, err := (&Pod{Name: "web", Namespace: testNamespace}).StreamLogs(t.Context(), cm, tail, false, nil)
	require.NoError(t, err)
	return out, asked
}

func TestStreamLogsDefaultsToLatestLines(t *testing.T) {
	out, asked := logsFrom(t, strings.Repeat("line\n", 100), 0)
	assert.Equal(t, "100", asked)
	assert.Contains(t, out, "Set tail for more")

	out, asked = logsFrom(t, "one\ntwo\n", 0)
	assert.Equal(t, "100", asked)
	assert.NotContains(t, out, "Set tail for more")

	_, asked = logsFrom(t, "one\n", 500)
	assert.Equal(t, "500", asked)
}

func TestStreamLogsKeepsTheEndWhenTooLong(t *testing.T) {
	out, _ := logsFrom(t, "oldest\n"+strings.Repeat("filler line\n", 20_000)+"newest\n", 30_000)

	assert.Contains(t, out, "newest")
	assert.NotContains(t, out, "oldest")
	assert.Contains(t, out, "truncated")
	assert.Less(t, len(out), 101*1024)
}

func TestListEventsReturnsTheLatest(t *testing.T) {
	var events []runtime.Object
	for i := range 150 {
		events = append(events, &corev1.Event{
			ObjectMeta:    metav1.ObjectMeta{Name: fmt.Sprintf("e%03d", i), Namespace: testNamespace},
			Type:          corev1.EventTypeNormal,
			Message:       fmt.Sprintf("message-%03d", i),
			LastTimestamp: metav1.NewTime(time.Now().Add(-time.Duration(150-i) * time.Minute)),
		})
	}
	cm := testmocks.NewMockClusterManager()
	cm.On("GetCurrentClient").Return(fake.NewSimpleClientset(events...), nil)

	out, err := (&Event{Namespace: testNamespace}).List(t.Context(), cm)
	require.NoError(t, err)
	assert.Equal(t, 100, strings.Count(out, "message-"))
	assert.Contains(t, out, "message-149")
	assert.NotContains(t, out, "message-049")
	assert.Contains(t, out, "50 older events not shown")

	out, err = (&Event{Namespace: testNamespace, Limit: 2}).List(t.Context(), cm)
	require.NoError(t, err)
	assert.Contains(t, out, "message-149")
	assert.Contains(t, out, "message-148")
	assert.Equal(t, 2, strings.Count(out, "message-"))
}
