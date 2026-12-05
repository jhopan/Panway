package common

import (
	"fmt"
	"runtime"
	"sync/atomic"
)

// Lightweight process counters exposed at /metrics.
//
// Panway already runs without Prometheus; adding a client library just for a
// few counters would grow the binary and the dependency tree. The text
// exposition format below is understood by Prometheus and Grafana Agent.
var (
	relayRequests  atomic.Int64
	relayErrors    atomic.Int64
	relayTokens    atomic.Int64
	relayQuotaUsed atomic.Int64
)

func IncRelayRequest() {
	relayRequests.Add(1)
}

func IncRelayError() {
	relayErrors.Add(1)
}

func AddRelayUsage(tokens, quota int64) {
	if tokens > 0 {
		relayTokens.Add(tokens)
	}
	if quota > 0 {
		relayQuotaUsed.Add(quota)
	}
}

// MetricsText renders the counters in Prometheus text exposition format.
//
// The panway_go_* series answer the sizing question: how much heap the
// process holds and how many goroutines are alive, so an operator can tell
// whether a 1 GB box is still enough.
func MetricsText() string {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	return fmt.Sprintf(`# HELP panway_relay_requests_total Relay requests received.
# TYPE panway_relay_requests_total counter
panway_relay_requests_total %d
# HELP panway_relay_errors_total Relay requests that ended with an error.
# TYPE panway_relay_errors_total counter
panway_relay_errors_total %d
# HELP panway_relay_tokens_total Prompt and completion tokens billed since start.
# TYPE panway_relay_tokens_total counter
panway_relay_tokens_total %d
# HELP panway_quota_billed_total Quota billed since start.
# TYPE panway_quota_billed_total counter
panway_quota_billed_total %d
# HELP panway_go_goroutines Goroutines currently running.
# TYPE panway_go_goroutines gauge
panway_go_goroutines %d
# HELP panway_go_heap_alloc_bytes Heap bytes currently in use.
# TYPE panway_go_heap_alloc_bytes gauge
panway_go_heap_alloc_bytes %d
# HELP panway_go_heap_inuse_bytes Heap bytes in in-use spans.
# TYPE panway_go_heap_inuse_bytes gauge
panway_go_heap_inuse_bytes %d
# HELP panway_go_sys_bytes Total bytes obtained from the OS by the runtime.
# TYPE panway_go_sys_bytes gauge
panway_go_sys_bytes %d
# HELP panway_go_gc_total Completed garbage collection cycles.
# TYPE panway_go_gc_total counter
panway_go_gc_total %d
`, relayRequests.Load(), relayErrors.Load(), relayTokens.Load(), relayQuotaUsed.Load(),
		runtime.NumGoroutine(), memory.Alloc, memory.HeapInuse, memory.Sys, memory.NumGC)
}
