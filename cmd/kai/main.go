package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/basebandit/kai"
	"github.com/basebandit/kai/cluster"
	"github.com/basebandit/kai/tools"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	if err := run(parseFlags()); err != nil {
		slog.Error("kai failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(o options) error {
	info, _ := debug.ReadBuildInfo()
	version = buildVersion(version, info)
	if o.showVersion {
		fmt.Printf("kai version %s (commit: %s, built: %s)\n", version, commit, date)
		return nil
	}

	slog.SetDefault(initLogger(o.logFormat, o.logLevel))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // a second signal ends kai at once

	cm, err := connect(ctx, o)
	if err != nil {
		return err
	}
	defer cm.StopAllPortForwards()

	s, err := newServer(o, cm)
	if err != nil {
		return err
	}
	if err := serve(ctx, o, s); err != nil {
		return err
	}
	slog.Info("server stopped")
	return nil
}

// connect loads the kubeconfig, or the pod's own credentials with -in-cluster.
func connect(ctx context.Context, o options) (*cluster.Manager, error) {
	cm := cluster.New(
		cluster.WithRequestTimeout(o.requestTimeout),
		cluster.WithUserAgent("kai/"+version),
		cluster.WithRateLimit(float32(o.kubeQPS), o.kubeBurst),
		cluster.WithReadOnly(o.readOnly),
		cluster.WithNamespaces(splitList(o.namespaces)...),
	)

	if o.inCluster {
		if err := cm.LoadInClusterConfig(ctx, o.contextName); err != nil {
			return nil, err
		}
		slog.Info("in-cluster config loaded", slog.String("context", o.contextName))
		return cm, nil
	}

	if err := cm.LoadKubeConfig(ctx, o.contextName, o.kubeconfig); err != nil {
		return nil, fmt.Errorf("failed to load kubeconfig %q: %w", o.kubeconfig, err)
	}
	slog.Info("kubeconfig loaded",
		slog.String("path", o.kubeconfig),
		slog.String("context", o.contextName),
	)
	return cm, nil
}

// newServer registers every tool that the options allow.
func newServer(o options, cm *cluster.Manager) (*kai.Server, error) {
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
	if err := s.CheckToolFilters(); err != nil {
		return nil, fmt.Errorf("invalid tool filter: %w", err)
	}
	return s, nil
}

// serve runs the chosen transport until it ends or ctx does.
func serve(ctx context.Context, o options, s *kai.Server) error {
	const starting = "starting server"

	switch o.transport {
	case "stdio", "":
		slog.Info(starting, slog.String("transport", "stdio"))
		return s.Serve(ctx)
	case "streamable-http", "http":
		slog.Info(starting, slog.String("transport", "streamable-http"), slog.String("address", o.sseAddr))
		return s.ServeStreamableHTTP(ctx, o.sseAddr)
	case "sse":
		slog.Warn("transport \"sse\" is deprecated; use \"sse-legacy\" or migrate to \"streamable-http\"")
		fallthrough
	case "sse-legacy":
		slog.Info(starting, slog.String("transport", "sse-legacy"), slog.String("address", o.sseAddr))
		return s.ServeSSE(ctx, o.sseAddr)
	default:
		return fmt.Errorf("unknown transport %q (valid: stdio, streamable-http, sse-legacy)", o.transport)
	}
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
