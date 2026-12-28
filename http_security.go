package kai

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
)

// WithAuthToken requires "Authorization: Bearer <token>" on every MCP endpoint
// of the HTTP transports. Health and readiness endpoints stay open for probes.
func WithAuthToken(token string) ServerOption {
	return func(c *serverConfig) {
		c.authToken = token
	}
}

// WithAllowedOrigins restricts browser access to the MCP endpoints. Requests
// carrying an Origin header that is not listed are rejected; requests without
// one (non-browser clients) are unaffected.
func WithAllowedOrigins(origins ...string) ServerOption {
	return func(c *serverConfig) {
		c.allowedOrigins = origins
	}
}

// protect applies the origin and token checks to an MCP endpoint.
func (s *Server) protect(next http.Handler) http.Handler {
	return s.checkOrigin(s.requireToken(next))
}

func (s *Server) checkOrigin(next http.Handler) http.Handler {
	if len(s.cfg.allowedOrigins) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && !slices.Contains(s.cfg.allowedOrigins, origin) {
			slog.Warn("rejected request from disallowed origin", slog.String("origin", origin))
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireToken(next http.Handler) http.Handler {
	if s.cfg.authToken == "" {
		return next
	}
	// Comparing digests keeps the comparison constant-time even when the
	// lengths differ.
	want := sha256.Sum256([]byte(s.cfg.authToken))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Browsers never attach credentials to a CORS preflight, which cannot
		// reach a tool; let the transport answer it.
		if r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		got := sha256.Sum256([]byte(token))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="kai"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// warnIfExposed logs when an unauthenticated MCP endpoint is reachable from
// other hosts: whoever connects acts with Kai's cluster permissions.
func (s *Server) warnIfExposed(addr string) {
	if s.cfg.authToken == "" && !isLoopback(addr) {
		slog.Warn("MCP endpoint is unauthenticated and not bound to loopback; set --auth-token or bind 127.0.0.1",
			slog.String("address", addr),
		)
	}
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
