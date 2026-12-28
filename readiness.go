package kai

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	readinessTTL     = 5 * time.Second
	readinessTimeout = 3 * time.Second
)

// readinessCache remembers the last readiness check.
type readinessCache struct {
	mu      sync.Mutex
	checked time.Time
	err     error
}

func (c *readinessCache) check(ctx context.Context, check func(context.Context) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.checked.IsZero() && time.Since(c.checked) < readinessTTL {
		return c.err
	}

	// Outlives the request: a prober that gives up must not cache a failure.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readinessTimeout)
	defer cancel()
	c.err = check(ctx)
	c.checked = time.Now()
	if c.err != nil {
		slog.Warn("readiness check failed", slog.String("error", c.err.Error()))
	}
	return c.err
}

// readyzHandler handles readiness probes. The cause of a failure is only
// logged, since the endpoint is unauthenticated.
func (s *Server) readyzHandler(w http.ResponseWriter, r *http.Request) {
	ready := s.ready.Load()
	if ready && s.cfg.readinessCheck != nil {
		ready = s.readiness.check(r.Context(), s.cfg.readinessCheck) == nil
	}

	code, body := http.StatusOK, `{"status":"ready"}`
	if !ready {
		code, body = http.StatusServiceUnavailable, `{"status":"not ready"}`
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if _, err := w.Write([]byte(body)); err != nil {
		slog.Warn("failed to write readyz response", slog.String("error", err.Error()))
	}
}

// endStreamsWith cancels GET requests once ctx ends. Those are the idle event
// streams, which http.Server.Shutdown would otherwise wait on until its
// deadline. Tool calls arrive as POST and are left to finish.
func endStreamsWith(ctx context.Context, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			reqCtx, cancel := context.WithCancel(r.Context())
			defer cancel()
			defer context.AfterFunc(ctx, cancel)()
			r = r.WithContext(reqCtx)
		}
		next.ServeHTTP(w, r)
	})
}

// unusedConnGrace is how long a connection may take to send its first request
// once shutdown starts. net/http allows five seconds.
const unusedConnGrace = time.Second

// dropUnusedConns makes srv close the connections that have carried no request
// soon after shutdown starts, so that spare ones do not hold it up.
func dropUnusedConns(srv *http.Server) {
	var unused sync.Map
	srv.ConnState = func(c net.Conn, state http.ConnState) {
		if state == http.StateNew {
			unused.Store(c, nil)
		} else {
			unused.Delete(c)
		}
	}
	srv.RegisterOnShutdown(func() {
		time.Sleep(unusedConnGrace)
		unused.Range(func(c, _ any) bool {
			_ = c.(net.Conn).Close()
			return true
		})
	})
}
