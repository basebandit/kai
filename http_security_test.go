package kai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testToken = "s3cret-token" // #nosec G101 -- test value
	initBody  = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
)

type reply struct {
	StatusCode int
	Header     http.Header
}

func call(t *testing.T, method, url string, header map[string]string) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(initBody))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	return reply{resp.StatusCode, resp.Header}
}

func TestAuthTokenStreamableHTTP(t *testing.T) {
	s := NewServer(WithAuthToken(testToken))
	base, _ := startServer(t, s.ServeStreamableHTTP) // /healthz answers without a token
	defer func() { _ = s.Shutdown(context.Background()) }()

	for name, tc := range map[string]struct {
		auth string
		want int
	}{
		"missing":      {"", http.StatusUnauthorized},
		"wrong":        {"Bearer nope", http.StatusUnauthorized},
		"wrong scheme": {"Basic " + testToken, http.StatusUnauthorized},
		"valid":        {"Bearer " + testToken, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			resp := call(t, http.MethodPost, base+"/mcp", map[string]string{"Authorization": tc.auth})
			assert.Equal(t, tc.want, resp.StatusCode)
		})
	}
}

func TestAuthTokenSSE(t *testing.T) {
	s := NewServer(WithAuthToken(testToken))
	base, _ := startServer(t, s.ServeSSE)
	defer func() { _ = s.Shutdown(context.Background()) }()

	assert.Equal(t, http.StatusUnauthorized, call(t, http.MethodGet, base+"/sse", nil).StatusCode)
	assert.Equal(t, http.StatusUnauthorized, call(t, http.MethodPost, base+"/message", nil).StatusCode)
	assert.Equal(t, http.StatusOK, call(t, http.MethodGet, base+"/readyz", nil).StatusCode)
}

func TestAllowedOrigins(t *testing.T) {
	s := NewServer(WithAuthToken(testToken), WithAllowedOrigins("https://ok.example"))
	base, _ := startServer(t, s.ServeStreamableHTTP)
	defer func() { _ = s.Shutdown(context.Background()) }()

	auth := "Bearer " + testToken
	post := func(origin string) reply {
		return call(t, http.MethodPost, base+"/mcp", map[string]string{"Authorization": auth, "Origin": origin})
	}
	assert.Equal(t, http.StatusForbidden, post("https://evil.example").StatusCode)
	assert.Equal(t, http.StatusOK, post("").StatusCode)

	allowed := post("https://ok.example")
	assert.Equal(t, http.StatusOK, allowed.StatusCode)
	assert.Equal(t, "https://ok.example", allowed.Header.Get("Access-Control-Allow-Origin"))

	preflight := call(t, http.MethodOptions, base+"/mcp", map[string]string{
		"Origin": "https://ok.example", "Access-Control-Request-Method": "POST",
	})
	assert.Less(t, preflight.StatusCode, 300)
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8080": true, "localhost:8080": true, "[::1]:8080": true,
		":8080": false, "0.0.0.0:8080": false, "10.0.0.5:80": false, "bad": false,
	} {
		assert.Equal(t, want, isLoopback(addr), addr)
	}
}

func TestOriginsWithoutAllowlist(t *testing.T) {
	origins := map[string]int{
		"":                          http.StatusOK,
		"http://localhost:6274":     http.StatusOK,
		"http://127.0.0.1:3000":     http.StatusOK,
		"http://[::1]:3000":         http.StatusOK,
		"https://evil.example":      http.StatusForbidden,
		"http://localhost.evil.com": http.StatusForbidden,
		"http://10.0.0.5:8080":      http.StatusForbidden,
		"null":                      http.StatusForbidden,
		"://bad":                    http.StatusForbidden,
	}
	s := NewServer()
	base, _ := startServer(t, s.ServeStreamableHTTP)
	defer func() { _ = s.Shutdown(context.Background()) }()
	for origin, want := range origins {
		got := call(t, http.MethodPost, base+"/mcp", map[string]string{"Origin": origin}).StatusCode
		assert.Equal(t, want, got, "Origin %q", origin)
	}

	sse := NewServer()
	base, _ = startServer(t, sse.ServeSSE)
	defer func() { _ = sse.Shutdown(context.Background()) }()
	evil := map[string]string{"Origin": "https://evil.example"}
	assert.Equal(t, http.StatusForbidden, call(t, http.MethodGet, base+"/sse", evil).StatusCode)
	assert.Equal(t, http.StatusForbidden, call(t, http.MethodPost, base+"/message", evil).StatusCode)
}
