package metrics

import (
	"sync"
)

// BridgeMetrics 桥接指标聚合（懒初始化）
type BridgeMetrics struct {
	IngestTotal         *CounterVec
	IngestErrors        *CounterVec
	IngestDuration      *HistogramVec
	OutboxFetched       *CounterVec
	OutboxDuration      *HistogramVec
	OutboxAcked         *CounterVec
	AckDuration         *HistogramVec
	CircuitBreakerState *GaugeVec
	PendingAckSize      *GaugeVec
	PendingDeadLetters  *GaugeVec
	DLQTotal            *CounterVec
	EmergencyStop       *GaugeVec
	IdempotencyHits     *CounterVec
	PIIRedactions       *CounterVec
	// IngestExtraDroppedKeys CH-37b：线路侧 Extra 因未通过白名单（或试图覆盖固定键）
	// 而被丢弃的累计计数。数值与 channelgw.IngestExtraDroppedKeys 同源（applyIngestExtra 双写）。
	IngestExtraDropped *CounterVec
}

var (
	bridgeOnce sync.Once
	bridge     *BridgeMetrics
)

// GetBridge 获取桥接指标（懒初始化，全局单例）
func GetBridge() *BridgeMetrics {
	bridgeOnce.Do(func() {
		bridge = &BridgeMetrics{
			IngestTotal: NewCounter(
				"bridge_ingest_total",
				"Total bridge ingest requests (POST /api/channelbus/gateway)",
				[]string{"channel", "agent_id"},
			),
			IngestErrors: NewCounter(
				"bridge_ingest_errors_total",
				"Total bridge ingest errors by error code",
				[]string{"channel", "error_code"},
			),
			IngestDuration: NewHistogram(
				"bridge_ingest_duration_ms",
				"Bridge ingest request duration in ms",
				[]string{"channel"},
				[]float64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000},
			),
			OutboxFetched: NewCounter(
				"bridge_outbox_fetched_total",
				"Total outbox messages fetched (GET /api/channelbus/outbox)",
				[]string{"channel", "agent_id"},
			),
			OutboxDuration: NewHistogram(
				"bridge_outbox_duration_ms",
				"Bridge outbox fetch request duration in ms",
				[]string{"channel"},
				[]float64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000},
			),
			OutboxAcked: NewCounter(
				"bridge_outbox_acked_total",
				"Total outbox ack results by status",
				[]string{"channel", "status"},
			),
			AckDuration: NewHistogram(
				"bridge_ack_duration_ms",
				"Bridge ack request duration in ms",
				[]string{"channel"},
				[]float64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000},
			),
			CircuitBreakerState: NewGauge(
				"bridge_circuit_breaker_state",
				"Circuit breaker state (0=CLOSED 1=HALF_OPEN 2=OPEN)",
				[]string{"channel"},
			),
			PendingAckSize: NewGauge(
				"bridge_pending_ack_size",
				"Current pendingAck queue size (waiting for ack)",
				[]string{"channel"},
			),
			PendingDeadLetters: NewGauge(
				"bridge_pending_dead_letters",
				"Current dead letters queue size (gave up retry)",
				[]string{"channel"},
			),
			DLQTotal: NewCounter(
				"bridge_dlq_total",
				"Total messages sent to DLQ (dead letter queue)",
				[]string{"channel", "reason"},
			),
			EmergencyStop: NewGauge(
				"bridge_emergency_stop",
				"Emergency stop status (0=active 1=stopped)",
				[]string{},
			),
			IdempotencyHits: NewCounter(
				"bridge_idempotency_hits_total",
				"Total idempotency hits (deduplication)",
				[]string{"endpoint"},
			),
			PIIRedactions: NewCounter(
				"bridge_pii_redactions_total",
				"Total PII redactions (sanitization)",
				[]string{"field"},
			),
			IngestExtraDropped: NewCounter(
				"bridge_ingest_extra_dropped_total",
				"Total inbound Extra keys dropped by the ingest whitelist (fixed-key override attempt or non-whitelisted key)",
				[]string{},
			),
		}
	})
	return bridge
}
