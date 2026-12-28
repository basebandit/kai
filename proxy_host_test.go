package kai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A proxy on the same host may forward the public host name over loopback. That
// must work, while a web page that rebinds its name to loopback stays blocked:
// browsers send its Origin with every POST.
func TestProxiedHostIsServedAndRebindingIsNot(t *testing.T) {
	for name, tc := range map[string]struct {
		method, path string
		serve        func(*Server) func(context.Context, string) error
	}{
		"streamable": {http.MethodPost, "/mcp", func(s *Server) func(context.Context, string) error { return s.ServeStreamableHTTP }},
		"sse":        {http.MethodGet, "/sse", func(s *Server) func(context.Context, string) error { return s.ServeSSE }},
	} {
		t.Run(name, func(t *testing.T) {
			s := NewServer()
			base, _ := startServer(t, tc.serve(s))
			defer func() { _ = s.Shutdown(context.Background()) }()

			send := func(origin string) int {
				req, err := http.NewRequestWithContext(t.Context(), tc.method, base+tc.path, strings.NewReader(
					`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`))
				require.NoError(t, err)
				req.Host = "kai.example.com"
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				if origin != "" {
					req.Header.Set("Origin", origin)
				}
				resp, err := http.DefaultClient.Do(req)
				require.NoError(t, err)
				_ = resp.Body.Close()
				return resp.StatusCode
			}

			assert.Equal(t, http.StatusOK, send(""))
			assert.Equal(t, http.StatusForbidden, send("http://kai.example.com"))
		})
	}
}
