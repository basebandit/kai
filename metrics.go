package kai

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// metrics holds a Server's collectors in a registry of its own, so importing
// this package registers nothing globally and several Servers can coexist.
type metrics struct {
	registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	active   prometheus.Gauge
}

func newMetrics() *metrics {
	m := &metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "kai_requests_total",
			Help: "Total number of MCP tool requests",
		}, []string{"tool", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "kai_request_duration_seconds",
			Help:    "Duration of MCP tool requests in seconds",
			Buckets: prometheus.DefBuckets,
		}, []string{"tool"}),
		active: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "kai_active_connections",
			Help: "HTTP requests in flight on the MCP endpoint, open event streams included",
		}),
	}
	m.registry.MustRegister(
		m.requests, m.duration, m.active,
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return m
}

func (m *metrics) handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// startMetricsServer serves /metrics on the dedicated address, if one is set.
func (s *Server) startMetricsServer() error {
	if !s.cfg.metricsEnabled || s.cfg.metricsAddr == "" {
		return nil
	}

	listener, err := net.Listen("tcp", s.cfg.metricsAddr)
	if err != nil {
		return fmt.Errorf("failed to listen for metrics on %s: %w", s.cfg.metricsAddr, err)
	}

	mux := http.NewServeMux()
	mux.Handle("/metrics", s.metrics.handler())
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	s.mu.Lock()
	s.metricsServer = srv
	s.mu.Unlock()

	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics server stopped", slog.String("error", err.Error()))
		}
	}()
	return nil
}
