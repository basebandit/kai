package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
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

	cm, err := connect(o)
	if err != nil {
		return err
	}
	s, err := newServer(o, cm)
	if err != nil {
		return err
	}
	return serveUntilSignal(o, s, cm)
}

// connect loads the kubeconfig, or the pod's own credentials with -in-cluster.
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
			return nil, err
		}
		slog.Info("in-cluster config loaded", slog.String("context", o.contextName))
		return cm, nil
	}

	if err := cm.LoadKubeConfig(o.contextName, o.kubeconfig); err != nil {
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

// serveUntilSignal returns when the transport ends or the process is told to stop.
func serveUntilSignal(o options, s *kai.Server, cm *cluster.Manager) error {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	served := make(chan error, 1)
	go func() { served <- serve(o, s) }()

	select {
	case err := <-served:
		if err == nil {
			slog.Info("server stopped")
		}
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
	slog.Info("server stopped")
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
