package kai

import (
	"context"
	"log/slog"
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

func (c *readinessCache) check(check func(context.Context) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.checked.IsZero() && time.Since(c.checked) < readinessTTL {
		return c.err
	}

	// Not tied to a request: a prober that gives up must not cache a failure.
	ctx, cancel := context.WithTimeout(context.Background(), readinessTimeout)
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
func (s *Server) readyzHandler(w http.ResponseWriter, _ *http.Request) {
	ready := s.ready.Load()
	if ready && s.cfg.readinessCheck != nil {
		ready = s.readiness.check(s.cfg.readinessCheck) == nil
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
