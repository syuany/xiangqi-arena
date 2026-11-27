package metrics

import (
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics aggregates core Prometheus collectors for Xiangqi Arena services.
type Metrics struct {
	gatherer prometheus.Gatherer

	// WSOnlineConnections tracks the current number of active WebSocket sessions.
	WSOnlineConnections prometheus.Gauge

	// ActiveRooms tracks the current number of active battle rooms on Gateway.
	ActiveRooms prometheus.Gauge

	// MovesTotal counts processed moves partitioned by game mode and result.
	MovesTotal *prometheus.CounterVec

	// MoveLatencySeconds records the end-to-end SubmitMove RPC duration.
	MoveLatencySeconds prometheus.Histogram

	// ShopPurchasesTotal counts skin shop purchase attempts partitioned by status.
	ShopPurchasesTotal *prometheus.CounterVec
}

var (
	defaultOnce    sync.Once
	defaultMetrics *Metrics
)

// Default returns the process-wide Metrics registered once on Prometheus's
// default registry, safe to call repeatedly from production code and tests.
func Default() *Metrics {
	defaultOnce.Do(func() {
		defaultMetrics = newWithRegisterer(prometheus.DefaultRegisterer, prometheus.DefaultGatherer)
	})
	return defaultMetrics
}

// New creates an isolated Metrics instance registered on reg. If reg is nil, a
// fresh prometheus.Registry is allocated so unit tests never collide.
func New(reg *prometheus.Registry) *Metrics {
	if reg == nil {
		reg = prometheus.NewRegistry()
	}
	return newWithRegisterer(reg, reg)
}

func newWithRegisterer(reg prometheus.Registerer, gatherer prometheus.Gatherer) *Metrics {
	m := &Metrics{
		gatherer: gatherer,
		WSOnlineConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "xiangqi_ws_online_connections",
			Help: "Current number of online WebSocket player connections.",
		}),
		ActiveRooms: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "xiangqi_active_rooms",
			Help: "Current number of active battle rooms managed by Gateway.",
		}),
		MovesTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "xiangqi_moves_total",
			Help: "Total number of chess moves processed, labeled by mode and result.",
		}, []string{"mode", "result"}),
		MoveLatencySeconds: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "xiangqi_move_latency_seconds",
			Help:    "Latency distribution of battle SubmitMove calls in seconds.",
			Buckets: prometheus.DefBuckets,
		}),
		ShopPurchasesTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "xiangqi_shop_purchases_total",
			Help: "Total number of shop purchase requests, labeled by status.",
		}, []string{"status"}),
	}

	reg.MustRegister(
		m.WSOnlineConnections,
		m.ActiveRooms,
		m.MovesTotal,
		m.MoveLatencySeconds,
		m.ShopPurchasesTotal,
	)
	return m
}

// Handler returns an HTTP handler exposing the metrics registered on this
// Metrics instance in Prometheus text exposition format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.gatherer, promhttp.HandlerOpts{})
}
