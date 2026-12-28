package kai

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Server wraps the MCP server to provide additional behavior
type Server struct {
	mcpServer *server.MCPServer
	cfg       *serverConfig
	metrics   *metrics
	ready     atomic.Bool

	// knownTools lists every tool offered to AddTool, registered or filtered out.
	knownTools []string

	// mu guards the HTTP servers, which the serving goroutine sets and Shutdown
	// reads.
	mu            sync.Mutex
	httpServer    *http.Server
	metricsServer *http.Server

	readiness readinessCache
}

// ServerOption configures the server
type ServerOption func(*serverConfig)

type serverConfig struct {
	version        string
	requestTimeout time.Duration
	tlsCertFile    string
	tlsKeyFile     string
	metricsEnabled bool
	metricsAddr    string
	authToken      string
	allowedOrigins []string
	readOnly       bool
	enabledTools   []string
	disabledTools  []string
	readinessCheck func(context.Context) error
}

// WithVersion sets the server version
func WithVersion(version string) ServerOption {
	return func(c *serverConfig) {
		c.version = version
	}
}

// WithRequestTimeout sets the default timeout for Kubernetes operations
func WithRequestTimeout(timeout time.Duration) ServerOption {
	return func(c *serverConfig) {
		c.requestTimeout = timeout
	}
}

// WithTLS enables TLS for the SSE server
func WithTLS(certFile, keyFile string) ServerOption {
	return func(c *serverConfig) {
		c.tlsCertFile = certFile
		c.tlsKeyFile = keyFile
	}
}

// WithMetrics enables Prometheus metrics endpoint
func WithMetrics(enabled bool) ServerOption {
	return func(c *serverConfig) {
		c.metricsEnabled = enabled
	}
}

// WithMetricsAddr serves /metrics on its own listener instead of the MCP port,
// so scrapers do not need network access to the MCP endpoint.
func WithMetricsAddr(addr string) ServerOption {
	return func(c *serverConfig) {
		c.metricsAddr = addr
	}
}

// WithReadinessCheck makes /readyz also depend on check, typically whether the
// cluster is reachable. Results are cached briefly, because the endpoint is
// unauthenticated and must not let callers flood the API server.
func WithReadinessCheck(check func(context.Context) error) ServerOption {
	return func(c *serverConfig) {
		c.readinessCheck = check
	}
}

// NewServer creates a new MCP server for Kubernetes
func NewServer(opts ...ServerOption) *Server {
	cfg := &serverConfig{
		version:        "0.0.1",
		requestTimeout: 30 * time.Second,
		metricsEnabled: true,
	}

	for _, opt := range opts {
		opt(cfg)
	}

	// Create the MCP server
	mcpServer := server.NewMCPServer(
		"Kubernetes MCP Server",
		cfg.version,
		server.WithResourceCapabilities(true, true),
		server.WithLogging(),
	)

	s := &Server{
		mcpServer: mcpServer,
		cfg:       cfg,
		metrics:   newMetrics(),
	}

	return s
}

// AddTool adds a tool to the MCP server, unless the configured tool filters
// exclude it.
func (s *Server) AddTool(tool mcp.Tool, handler server.ToolHandlerFunc) {
	s.knownTools = append(s.knownTools, tool.Name)
	if !s.cfg.allowsTool(tool) {
		slog.Debug("tool not registered", slog.String("tool", tool.Name))
		return
	}

	originalHandler := handler
	handler = func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		toolName := request.Params.Name
		slog.Info("tool request received", slog.String("tool", toolName))

		start := time.Now()
		result, err := originalHandler(ctx, request)
		duration := time.Since(start).Seconds()

		status := "success"
		if err != nil || (result != nil && result.IsError) {
			status = "error"
		}

		slog.Info("tool request completed",
			slog.String("tool", toolName),
			slog.String("status", status),
			slog.Float64("duration_seconds", duration),
		)

		if s.cfg.metricsEnabled {
			s.metrics.requests.WithLabelValues(toolName, status).Inc()
			s.metrics.duration.WithLabelValues(toolName).Observe(duration)
		}

		return result, err
	}
	s.mcpServer.AddTool(tool, handler)
}

// CheckToolFilters reports names in the enabled and disabled lists that match
// no tool. Call it once every tool has been added: a misspelled entry in the
// disabled list would otherwise leave that tool available.
func (s *Server) CheckToolFilters() error {
	var unknown []string
	for _, name := range slices.Concat(s.cfg.enabledTools, s.cfg.disabledTools) {
		if !slices.Contains(s.knownTools, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("unknown tools in enable/disable list: %s", strings.Join(unknown, ", "))
	}
	return nil
}

// Tools returns the registered tools by name.
func (s *Server) Tools() map[string]*server.ServerTool {
	return s.mcpServer.ListTools()
}

// GetRequestTimeout returns the configured request timeout
func (s *Server) GetRequestTimeout() time.Duration {
	return s.cfg.requestTimeout
}

// SetReady marks the server as ready to accept requests
func (s *Server) SetReady(ready bool) {
	s.ready.Store(ready)
}

// Serve starts the server using stdio transport (for Claude Desktop, etc.)
func (s *Server) Serve() error {
	s.SetReady(true)
	return server.ServeStdio(s.mcpServer)
}

// ServeStreamableHTTP starts the server using the Streamable HTTP transport
// (MCP spec 2025-03-26). The MCP endpoint is exposed at /mcp; health, ready,
// and metrics endpoints are served from the same listener.
func (s *Server) ServeStreamableHTTP(addr string) error {
	streamSrv := server.NewStreamableHTTPServer(s.mcpServer,
		server.WithStreamableHTTPCORS(server.WithCORSAllowedOrigins(s.cfg.allowedOrigins...)),
		// checkOrigin stops DNS rebinding; the library's Host check would also
		// refuse proxies that forward the public host name over loopback.
		server.WithDisableLocalhostProtection(true),
	)

	mux := http.NewServeMux()
	s.registerOpsEndpoints(mux)

	mux.Handle("/mcp", s.protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.metrics.active.Inc()
		defer s.metrics.active.Dec()
		streamSrv.ServeHTTP(w, r)
	})))

	base := s.baseURL(addr)
	slog.Info("streamable-http server endpoints",
		slog.String("mcp", base+"/mcp"),
		slog.String("health", base+"/healthz"),
		slog.String("ready", base+"/readyz"),
	)

	return s.runHTTP(addr, mux)
}

// ServeSSE starts the server using the legacy HTTP+SSE transport (MCP spec
// 2024-11-05). Kept for compatibility with older clients; new deployments
// should use ServeStreamableHTTP.
func (s *Server) ServeSSE(addr string) error {
	sseServer := server.NewSSEServer(s.mcpServer,
		server.WithSSECORS(server.WithCORSAllowedOrigins(s.cfg.allowedOrigins...)),
		server.WithSSEDisableLocalhostProtection(true), // as in ServeStreamableHTTP
	)

	mux := http.NewServeMux()
	s.registerOpsEndpoints(mux)

	mux.Handle("/sse", s.protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.metrics.active.Inc()
		defer s.metrics.active.Dec()
		sseServer.ServeHTTP(w, r)
	})))
	mux.Handle("/message", s.protect(sseServer))

	base := s.baseURL(addr)
	slog.Info("sse-legacy server endpoints",
		slog.String("sse", base+"/sse"),
		slog.String("health", base+"/healthz"),
		slog.String("ready", base+"/readyz"),
	)

	return s.runHTTP(addr, mux)
}

// baseURL returns the URL clients use to reach a listener on addr.
func (s *Server) baseURL(addr string) string {
	scheme := "http"
	if s.cfg.tlsCertFile != "" {
		scheme = "https"
	}
	return scheme + "://" + addr
}

// registerOpsEndpoints wires the health, readiness, and metrics endpoints
// shared by every HTTP-based transport.
func (s *Server) registerOpsEndpoints(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", s.healthzHandler)
	mux.HandleFunc("/readyz", s.readyzHandler)
	if s.cfg.metricsEnabled && s.cfg.metricsAddr == "" {
		mux.Handle("/metrics", s.metrics.handler())
	}
}

// runHTTP listens on addr and serves handler until Shutdown is called.
//
// WriteTimeout is zero because both Streamable HTTP (chunked SSE responses) and
// the legacy SSE transport keep connections open indefinitely. ReadHeaderTimeout
// bounds slow clients without putting a deadline on those streams.
func (s *Server) runHTTP(addr string, handler http.Handler) error {
	streams, stopStreams := context.WithCancel(context.Background())
	defer stopStreams()

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           endStreamsWith(streams, handler),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	httpServer.RegisterOnShutdown(stopStreams)
	dropUnusedConns(httpServer)

	useTLS := s.cfg.tlsCertFile != "" || s.cfg.tlsKeyFile != ""
	if useTLS {
		tlsConfig, err := TLSConfig(s.cfg.tlsCertFile, s.cfg.tlsKeyFile)
		if err != nil {
			return err
		}
		httpServer.TLSConfig = tlsConfig
	}

	s.warnIfExposed(addr)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}

	if err := s.startMetricsServer(); err != nil {
		_ = listener.Close()
		return err
	}

	s.mu.Lock()
	s.httpServer = httpServer
	s.mu.Unlock()
	s.SetReady(true)

	if useTLS {
		slog.Info("TLS enabled", slog.String("cert", s.cfg.tlsCertFile))
		err = httpServer.ServeTLS(listener, "", "")
	} else {
		err = httpServer.Serve(listener)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown gracefully shuts down the server
func (s *Server) Shutdown(ctx context.Context) error {
	s.SetReady(false)

	s.mu.Lock()
	servers := []*http.Server{s.httpServer, s.metricsServer}
	s.mu.Unlock()

	var errs []error
	for _, srv := range servers {
		if srv != nil {
			errs = append(errs, srv.Shutdown(ctx))
		}
	}
	return errors.Join(errs...)
}

// healthzHandler handles liveness probes
func (s *Server) healthzHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(`{"status":"healthy"}`)); err != nil {
		slog.Warn("failed to write healthz response", slog.String("error", err.Error()))
	}
}

// TLSConfig returns a TLS configuration for secure connections. Both files are
// required: serving plain HTTP because one was forgotten would be worse than
// refusing to start.
func TLSConfig(certFile, keyFile string) (*tls.Config, error) {
	if certFile == "" || keyFile == "" {
		return nil, errors.New("TLS needs both a certificate and a key file")
	}

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load TLS certificates: %w", err)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}, nil
}
