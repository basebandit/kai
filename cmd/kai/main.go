package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/basebandit/kai/tools"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// buildVersion returns the version set by the release build, or else the one
// that "go install" records in the binary.
func buildVersion(linked string, info *debug.BuildInfo) string {
	if linked != "dev" || info == nil || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return linked
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

type options struct {
	kubeconfig     string
	contextName    string
	inCluster      bool
	transport      string
	sseAddr        string
	logFormat      string
	logLevel       string
	tlsCert        string
	tlsKey         string
	requestTimeout time.Duration
	metricsEnabled bool
	metricsAddr    string
	authToken      string
	allowedOrigins string
	readOnly       bool
	enableTools    string
	disableTools   string
	namespaces     string
	kubeQPS        float64
	kubeBurst      int
	showVersion    bool
}

func parseFlags() options {
	var o options
	flag.StringVar(&o.kubeconfig, "kubeconfig", "", "Path to kubeconfig file (default: KUBECONFIG, then ~/.kube/config)")
	flag.StringVar(&o.contextName, "context", "local", "Name for the loaded context")
	flag.BoolVar(&o.inCluster, "in-cluster", false, "Use in-cluster Kubernetes configuration (for running inside a pod)")
	flag.StringVar(&o.transport, "transport", "stdio", "Transport mode: stdio (default), streamable-http, or sse-legacy. \"sse\" is accepted as a deprecated alias of \"sse-legacy\".")
	flag.StringVar(&o.sseAddr, "sse-addr", ":8080", "Address for the HTTP listener (used with streamable-http or sse-legacy). The flag name is kept for backwards compatibility.")
	flag.StringVar(&o.logFormat, "log-format", "json", "Log format: json (default) or text")
	flag.StringVar(&o.logLevel, "log-level", "info", "Log level: debug, info, warn, error")
	flag.StringVar(&o.tlsCert, "tls-cert", "", "Path to TLS certificate file (enables HTTPS for SSE)")
	flag.StringVar(&o.tlsKey, "tls-key", "", "Path to TLS private key file (enables HTTPS for SSE)")
	flag.DurationVar(&o.requestTimeout, "request-timeout", 30*time.Second, "Timeout for Kubernetes API requests")
	flag.BoolVar(&o.metricsEnabled, "metrics", true, "Enable Prometheus metrics endpoint at /metrics")
	flag.StringVar(&o.metricsAddr, "metrics-addr", "", "Serve /metrics on this separate address instead of the MCP listener")
	flag.StringVar(&o.authToken, "auth-token", "", "Bearer token required on the HTTP MCP endpoints. Prefer the KAI_AUTH_TOKEN environment variable: flags are visible in the process list")
	flag.StringVar(&o.allowedOrigins, "allowed-origins", "", "Comma-separated browser origins allowed to call the HTTP MCP endpoints (default: pages on localhost only)")
	flag.BoolVar(&o.readOnly, "read-only", false, "Register only read-only tools and refuse any Kubernetes request that could change the cluster")
	flag.StringVar(&o.enableTools, "enable-tools", "", "Comma-separated tools to register (default all)")
	flag.StringVar(&o.disableTools, "disable-tools", "", "Comma-separated tools to leave out; wins over --enable-tools")
	flag.StringVar(&o.namespaces, "namespaces", "", "Comma-separated namespaces Kai may access; cluster-scoped resources and all-namespace queries are refused")
	flag.Float64Var(&o.kubeQPS, "kube-qps", 50, "Maximum sustained requests per second to each Kubernetes API server")
	flag.IntVar(&o.kubeBurst, "kube-burst", 100, "Maximum burst of requests to each Kubernetes API server")
	flag.BoolVar(&o.showVersion, "version", false, "Show version information")
	flag.Parse()

	if o.authToken == "" {
		o.authToken = os.Getenv("KAI_AUTH_TOKEN")
	}
	return o
}

func main() {
	info, _ := debug.ReadBuildInfo()
	version = buildVersion(version, info)

	o := parseFlags()
	slog.SetDefault(initLogger(o.logFormat, o.logLevel))

	if o.showVersion {
		fmt.Printf("kai version %s (commit: %s, built: %s)\n", version, commit, date)
		return
	}

	cm, err := connect(o)
	if err != nil {
		os.Exit(1)
	}

	s := newServer(o, cm)
	if err := s.CheckToolFilters(); err != nil {
		slog.Error("invalid tool filter", slog.String("error", err.Error()))
		os.Exit(1)
	}

	if err := serveUntilSignal(o, s, cm); err != nil {
		slog.Error("server error", slog.String("error", err.Error()))
		os.Exit(1)
	}
	slog.Info("server stopped")
}

// connect loads the cluster configuration and logs the outcome.
func connect(o options) (*cluster.Manager, error) {
	cm := cluster.New(
		cluster.WithRequestTimeout(o.requestTimeout),
		cluster.WithUserAgent("kai/"+version),
		cluster.WithRateLimit(float32(o.kubeQPS), o.kubeBurst),
		cluster.WithReadOnly(o.readOnly),
		cluster.WithNamespaces(splitList(o.namespaces)...),
	)

	if o.inCluster {
		if err := cm.LoadInClusterConfig(o.contextName); err != nil {
			slog.Error("failed to load in-cluster config", slog.String("error", err.Error()))
			return nil, err
		}
		slog.Info("in-cluster config loaded", slog.String("context", o.contextName))
		return cm, nil
	}

	if err := cm.LoadKubeConfig(o.contextName, o.kubeconfig); err != nil {
		slog.Error("failed to load kubeconfig",
			slog.String("path", o.kubeconfig),
			slog.String("error", err.Error()),
		)
		return nil, err
	}
	slog.Info("kubeconfig loaded",
		slog.String("path", o.kubeconfig),
		slog.String("context", o.contextName),
	)
	return cm, nil
}

func newServer(o options, cm *cluster.Manager) *kai.Server {
	disabledTools := splitList(o.disableTools)
	if o.inCluster {
		// These listen on localhost, which inside a pod nobody else can reach.
		disabledTools = append(disabledTools, "start_port_forward", "stop_port_forward", "list_port_forwards")
	}

	opts := []kai.ServerOption{
		kai.WithVersion(version),
		kai.WithRequestTimeout(o.requestTimeout),
		kai.WithMetrics(o.metricsEnabled),
		kai.WithMetricsAddr(o.metricsAddr),
		kai.WithAuthToken(o.authToken),
		kai.WithAllowedOrigins(splitList(o.allowedOrigins)...),
		kai.WithReadinessCheck(cm.Ping),
		kai.WithReadOnly(o.readOnly),
		kai.WithEnabledTools(splitList(o.enableTools)...),
		kai.WithDisabledTools(disabledTools...),
	}
	if o.tlsCert != "" || o.tlsKey != "" {
		opts = append(opts, kai.WithTLS(o.tlsCert, o.tlsKey))
	}

	s := kai.NewServer(opts...)
	registerAllTools(s, cm)
	return s
}

// serveUntilSignal returns when the transport ends or the process is told to stop.
func serveUntilSignal(o options, s *kai.Server, cm *cluster.Manager) error {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	served := make(chan error, 1)
	go func() { served <- serve(o, s) }()

	select {
	case err := <-served:
		return err
	case sig := <-stop:
		slog.Info("shutdown initiated", slog.String("signal", sig.String()))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		slog.Error("shutdown error", slog.String("error", err.Error()))
	}
	cm.StopAllPortForwards()
	return nil
}

func serve(o options, s *kai.Server) error {
	const starting = "starting server"

	switch o.transport {
	case "stdio", "":
		slog.Info(starting, slog.String("transport", "stdio"))
		return s.Serve()
	case "streamable-http", "http":
		slog.Info(starting, slog.String("transport", "streamable-http"), slog.String("address", o.sseAddr))
		return s.ServeStreamableHTTP(o.sseAddr)
	case "sse":
		slog.Warn("transport \"sse\" is deprecated; use \"sse-legacy\" or migrate to \"streamable-http\"")
		fallthrough
	case "sse-legacy":
		slog.Info(starting, slog.String("transport", "sse-legacy"), slog.String("address", o.sseAddr))
		return s.ServeSSE(o.sseAddr)
	default:
		return fmt.Errorf("unknown transport %q (valid: stdio, streamable-http, sse-legacy)", o.transport)
	}
}

// splitList parses a comma-separated flag value, dropping blanks.
func splitList(value string) []string {
	var items []string
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

func initLogger(format, level string) *slog.Logger {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: lvl,
	}

	var handler slog.Handler
	switch format {
	case "text":
		handler = slog.NewTextHandler(os.Stderr, opts)
	default:
		handler = slog.NewJSONHandler(os.Stderr, opts)
	}

	return slog.New(handler)
}

func registerAllTools(s *kai.Server, cm *cluster.Manager) {
	tools.RegisterNamespaceTools(s, cm)
	tools.RegisterPodTools(s, cm)
	tools.RegisterDeploymentTools(s, cm)
	tools.RegisterServiceTools(s, cm)
	tools.RegisterContextTools(s, cm)
	tools.RegisterConfigMapTools(s, cm)
	tools.RegisterSecretTools(s, cm)
	tools.RegisterJobTools(s, cm)
	tools.RegisterCronJobTools(s, cm)
	tools.RegisterIngressTools(s, cm)
	tools.RegisterOperationsTools(s, cm)
	tools.RegisterEventTools(s, cm)
	tools.RegisterNodeTools(s, cm)
	tools.RegisterHealthTools(s, cm)
	tools.RegisterStorageTools(s, cm)
	tools.RegisterRBACTools(s, cm)
	tools.RegisterCustomResourceTools(s, cm)
	tools.RegisterApplyTools(s, cm)
	tools.RegisterDeleteTools(s, cm)
}
