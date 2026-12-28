package cluster

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
)

func TestPortForwardTriesWebSocketThenSPDY(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.Method+" "+r.Header.Get("Upgrade")+" "+r.URL.Path)
		http.Error(w, "no upgrade", http.StatusBadRequest)
	}))
	defer srv.Close()

	// The server sits below a path prefix, as behind a proxy like Rancher.
	dialer, err := portForwardDialer(&rest.Config{Host: srv.URL + "/k8s/c-1"}, "ns", "web")
	require.NoError(t, err)
	_, _, err = dialer.Dial("portforward.k8s.io")
	require.Error(t, err)

	path := "/k8s/c-1/api/v1/namespaces/ns/pods/web/portforward"
	assert.Equal(t, []string{"GET websocket " + path, "POST SPDY/3.1 " + path}, seen)
}
