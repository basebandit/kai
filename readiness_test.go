package kai

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadyzReflectsCheckAndCachesIt(t *testing.T) {
	var calls atomic.Int32
	s := NewServer(WithReadinessCheck(func(context.Context) error {
		calls.Add(1)
		return errors.New("cluster unreachable")
	}))
	base, _ := startServer(t, s.ServeStreamableHTTP)
	defer func() { _ = s.Shutdown(context.Background()) }()

	for range 3 {
		assert.Equal(t, http.StatusServiceUnavailable, call(t, http.MethodGet, base+"/readyz", nil).StatusCode)
	}
	assert.EqualValues(t, 1, calls.Load())
	assert.Equal(t, http.StatusOK, call(t, http.MethodGet, base+"/healthz", nil).StatusCode)
}

func TestShutdownEndsOpenEventStreams(t *testing.T) {
	for name, tc := range map[string]struct {
		path  string
		serve func(*Server) func(context.Context, string) error
	}{
		"streamable": {"/mcp", func(s *Server) func(context.Context, string) error { return s.ServeStreamableHTTP }},
		"sse":        {"/sse", func(s *Server) func(context.Context, string) error { return s.ServeSSE }},
	} {
		t.Run(name, func(t *testing.T) {
			s := NewServer()
			base, _ := startServer(t, tc.serve(s))

			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+tc.path, nil)
			require.NoError(t, err)
			req.Header.Set("Accept", "text/event-stream")
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer func() { _ = resp.Body.Close() }()
			require.Equal(t, http.StatusOK, resp.StatusCode)

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			assert.NoError(t, s.Shutdown(ctx), "an open stream must not hold up shutdown")
		})
	}
}

// Clients open spare connections that never carry a request. net/http waits
// five seconds for those before it shuts down.
func TestShutdownDropsUnusedConnections(t *testing.T) {
	s := NewServer()
	base, _ := startServer(t, s.ServeStreamableHTTP)

	conn, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	// Served after the dial, so the server has accepted conn by now.
	require.Equal(t, http.StatusOK, call(t, http.MethodGet, base+"/healthz", nil).StatusCode)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	assert.NoError(t, s.Shutdown(ctx))
}
