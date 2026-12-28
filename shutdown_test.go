package kai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const slowCall = `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"slow","arguments":{}}}`

// slowTool is a tool call that runs until it is released or cancelled.
type slowTool struct {
	started, release, cancelled chan struct{}
}

func newSlowTool(s *Server) slowTool {
	slow := slowTool{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	s.AddTool(mcp.NewTool("slow"), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		close(slow.started)
		select {
		case <-slow.release:
			return mcp.NewToolResultText("finished"), nil
		case <-ctx.Done():
			close(slow.cancelled)
			return nil, ctx.Err()
		}
	})
	return slow
}

func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for " + what)
		panic("unreachable")
	}
}

// callSlow serves s until stop is called, with a call to the slow tool running.
func callSlow(t *testing.T, s *Server, slow slowTool) (stop context.CancelFunc, served <-chan error, answer <-chan string) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	base, served := startServer(t, func(_ context.Context, addr string) error { return s.ServeStreamableHTTP(ctx, addr) })

	session := call(t, http.MethodPost, base+"/mcp", map[string]string{"Accept": "application/json, text/event-stream"})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/mcp", strings.NewReader(slowCall))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Session-Id", session.Header.Get("Mcp-Session-Id"))

	body := make(chan string, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			body <- err.Error()
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()
	wait(t, slow.started, "the call to start")
	return stop, served, body
}

func TestEndedContextLetsRunningCallsFinish(t *testing.T) {
	s := NewServer()
	slow := newSlowTool(s)
	stop, served, answer := callSlow(t, s, slow)

	stop()
	select {
	case err := <-served:
		t.Fatalf("stopped with a call still running: %v", err)
	case <-slow.cancelled:
		t.Fatal("the running call was cancelled")
	case <-time.After(200 * time.Millisecond):
	}

	close(slow.release)
	assert.Contains(t, wait(t, answer, "the answer"), "finished")
	assert.NoError(t, wait(t, served, "the server to stop"))
}

func TestCallsAreCancelledWhenTimeToFinishRunsOut(t *testing.T) {
	s := NewServer()
	s.cfg.drainTimeout = 50 * time.Millisecond
	slow := newSlowTool(s)
	stop, served, _ := callSlow(t, s, slow)

	stop()
	assert.ErrorIs(t, wait(t, served, "the server to stop"), context.DeadlineExceeded)
	wait(t, slow.cancelled, "the call to be cancelled")
}

func TestStdioCancelsRunningCallsAndWaitsForThem(t *testing.T) {
	s := NewServer()
	slow := newSlowTool(s)
	ctx, stop := context.WithCancel(t.Context())
	in, client := io.Pipe()
	defer func() { _ = client.Close() }()

	served := make(chan error, 1)
	go func() { served <- s.serveStdio(ctx, in, io.Discard) }()
	_, err := io.WriteString(client, slowCall+"\n")
	require.NoError(t, err)
	wait(t, slow.started, "the call to start")

	stop()
	assert.NoError(t, wait(t, served, "the server to stop"))
	select {
	case <-slow.cancelled:
	default:
		t.Fatal("returned before the running call stopped")
	}
}
