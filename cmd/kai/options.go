package main

import (
	"flag"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"time"
)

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

// buildVersion returns the version set by the release build, or else the one
// that "go install" records in the binary.
func buildVersion(linked string, info *debug.BuildInfo) string {
	if linked != "dev" || info == nil || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return linked
	}
	return strings.TrimPrefix(info.Main.Version, "v")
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
