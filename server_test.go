package kai

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var usedAddrs sync.Map

// freeAddr returns a loopback address that was free a moment ago. The system may
// offer a released port again, so it never returns the same address twice.
func freeAddr(t *testing.T) string {
	t.Helper()
	for {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		addr := l.Addr().String()
		require.NoError(t, l.Close())
		if _, used := usedAddrs.LoadOrStore(addr, true); !used {
			return addr
		}
	}
}

// startServer runs serve in the background, waits until it answers /healthz,
// and returns its base URL and a channel carrying serve's result.
func startServer(t *testing.T, serve func(ctx context.Context, addr string) error) (string, <-chan error) {
	t.Helper()
	addr := freeAddr(t)
	done := make(chan error, 1)
	go func() {
		err := serve(t.Context(), addr)
		if err != nil {
			slog.Error("server stopped", slog.String("error", err.Error()))
		}
		done <- err
	}()

	base := "http://" + addr
	require.Eventually(t, func() bool {
		resp, err := http.Get(base + "/healthz") // #nosec G107
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}, 5*time.Second, 10*time.Millisecond)
	return base, done
}

func TestShutdownStopsServingCleanly(t *testing.T) {
	s := NewServer()
	_, done := startServer(t, s.ServeStreamableHTTP)

	require.NoError(t, s.Shutdown(context.Background()))
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
	assert.False(t, s.ready.Load())
}

func TestShutdownBeforeServe(t *testing.T) {
	assert.NoError(t, NewServer().Shutdown(context.Background()))
}

func TestPartialTLSConfigRefusesToStart(t *testing.T) {
	for name, opt := range map[string]ServerOption{
		"cert only": WithTLS("cert.pem", ""),
		"key only":  WithTLS("", "key.pem"),
	} {
		t.Run(name, func(t *testing.T) {
			s := NewServer(opt)
			assert.ErrorContains(t, s.ServeStreamableHTTP(t.Context(), freeAddr(t)), "both a certificate and a key")
			assert.False(t, s.ready.Load())
		})
	}
}

func TestListenFailureIsNotReady(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = l.Close() }()

	s := NewServer()
	require.Error(t, s.ServeStreamableHTTP(t.Context(), l.Addr().String()))
	assert.False(t, s.ready.Load())
}

func TestOpsEndpoints(t *testing.T) {
	s := NewServer()
	base, _ := startServer(t, s.ServeSSE)
	defer func() { _ = s.Shutdown(context.Background()) }()

	for path, want := range map[string]string{"/healthz": "healthy", "/readyz": "ready", "/metrics": "go_goroutines"} {
		resp, err := http.Get(base + path) // #nosec G107
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode, path)
		assert.Contains(t, string(body), want, path)
	}
}

func TestBaseURLScheme(t *testing.T) {
	assert.Equal(t, "http://127.0.0.1:8080", NewServer().baseURL("127.0.0.1:8080"))
	assert.Equal(t, "https://127.0.0.1:8080", NewServer(WithTLS("cert.pem", "key.pem")).baseURL("127.0.0.1:8080"))
}
