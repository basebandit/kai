package cluster

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
)

func TestClientTuning(t *testing.T) {
	var agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.UserAgent()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"gitVersion":"v1.34.0"}`))
	}))
	defer srv.Close()

	config := &rest.Config{Host: srv.URL}
	clients, err := New(WithUserAgent("kai/1.2.3"), WithRateLimit(50, 100)).clientsForConfig(config)
	require.NoError(t, err)
	require.NoError(t, testConnection(t.Context(), clients.typed))

	assert.Equal(t, "kai/1.2.3", agent)
	assert.InDelta(t, 50, config.QPS, 0)
	assert.Equal(t, 100, config.Burst)
}
