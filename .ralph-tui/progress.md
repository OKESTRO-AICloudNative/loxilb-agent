# Ralph Progress Log

This file tracks progress across iterations. Agents update this file
after each iteration and it's included in prompts for context.

## Codebase Patterns (Study These First)

*Add reusable patterns discovered during development here.*

### Non-Blocking Channel Publication Pattern
When a monitor needs to publish events to a subscriber (e.g., CrossLayerCorrelator), use a buffered channel with non-blocking `select/default` and an atomic drop counter. The publisher owns the channel lifecycle: creates in constructor, drains+closes in Stop() after wg.Wait(). The subscriber receives a read-only `<-chan T` via a public accessor. This pattern appears in `VLLMMarkerMonitor.outEventCh` → `EventCh()` → `CrossLayerCorrelator.SetVLLMEventChannel()`.

### Build-Level Package Isolation
Framework monitors (pkg/aimon/vllm) must NOT import device-level packages (pkg/gpumon, pkg/commonmon). This ensures that `go build ./pkg/aimon/vllm/` doesn't transitively pull in GPU/network C headers. Cross-layer communication uses channel wiring in main, not direct imports.

### Delta-Based Prometheus Counter from Cumulative Source
When a source provides cumulative counters (e.g., `GetStatistics().timedOut` or BPF map values), convert to Prometheus Counter deltas: store last snapshot in `atomic.LoadUint64/StoreUint64`, compute `delta = current - lastSnapshot` on each tick, then call `.Add(float64(delta))`. This avoids double-counting and handles counter monotonicity correctly. Used in `periodicCleanup()` for both `CorrelatorEvictions` and `RingbufBPFDropsTotal`.

### Dual-Namespace Metrics Pattern
VLLMMetrics uses `loxilb_agent` namespace for framework-level metrics (schedule, prefill timing, decode throughput) while CrossLayerMetrics uses `loxilb_vllm` namespace for cross-layer correlation metrics (CUDA memory per phase, network I/O per request). This separation allows Grafana dashboards to target cross-layer metrics independently. AllCollectors() nil-guards optional metric groups before appending.

---

## 2026-02-26 - US-303
- **What was implemented**: VLLMMarkerMonitor event channel exposure — already fully implemented in prior iterations
- **Files changed**: None (all code already in place)
- **Verification**:
  - `outEventCh` field: buffered chan (size 1000 via `outEventChSize` constant) — `vllm_marker_monitor.go:84,131,202`
  - `EventCh()` public accessor returning `<-chan common.AIFrameworkEvent` — `vllm_marker_monitor.go:215-219`
  - No gpumon/commonmon imports — only `pkg/aimon/common`, stdlib, cilium/ebpf, prometheus
  - Non-blocking emit with atomic drop counter — `vllm_marker_monitor.go:1095-1098`
  - Stop() drains+closes outEventCh after wg.Wait() — `vllm_marker_monitor.go:1139-1163`
  - Unit tests: `TestVLLMMarkerMonitor_EventChPublishes`, `_EventChNonBlocking`, `_EventChAllTypes` — `eventch_test.go`
  - CrossLayerCorrelator wiring: `SetVLLMEventChannel(<-chan AIFrameworkEvent)` — `cross_layer_correlator.go:127`
- **Learnings:**
  - All event types are published (not just RequestComplete) — CrossLayerCorrelator needs phase events for CUDA/network attribution
  - The `outEventsDropped` counter uses atomic uint64 instead of selfMetrics (US-403 dependency) — will be migrated when selfMetrics is implemented
  - Linux build tags prevent local `go vet` on macOS — use remote gate scripts for CI verification
---

## 2026-02-26 - US-304
- **What was implemented**: CrossLayerMetrics struct and constructor for per-request CUDA and network Prometheus histograms
- **Files changed**:
  - `pkg/aimon/common/metrics_registry.go` — Added CrossLayerMetrics struct, NewCrossLayerMetrics(), Collectors() method; added CrossLayer field to VLLMMetrics; updated AllCollectors() with nil-guard
  - `pkg/aimon/common/cross_layer_metrics_test.go` — New test file with 5 tests: TestNewCrossLayerMetrics (field validation, registration, namespace verification), TestNewCrossLayerMetrics_MemoryBuckets (17 buckets 1MB–64GB), TestNewCrossLayerMetrics_KernelCountBuckets (11 buckets 1–1024), TestVLLMMetrics_AllCollectors_IncludesCrossLayer, TestVLLMMetrics_AllCollectors_NilGuardCrossLayer
- **Learnings:**
  - prometheus.ExponentialBuckets(start, factor, count) generates `count` buckets starting at `start`, each multiplied by `factor` — 1<<20 with factor 2 and count 17 exactly spans 1MB to 64GB (2^20 to 2^36)
  - Prometheus auto-appends `_total` suffix to counter metric names — when testing gathered metric names, expect `loxilb_vllm_cuda_attribution_hits_total` not `loxilb_vllm_cuda_attribution_hits`
  - Nil-guard pattern for optional metric groups in AllCollectors() prevents panics when CrossLayer is not initialized (e.g., in test scenarios or future conditional initialization)
  - CUDAAttributionHits/Misses use single `instance` label (not `instance, device_id`) since attribution is request-level, not device-level
---

## 2026-02-26 - US-403
- **What was implemented**: AgentSelfMetrics struct exposing monitor operational state as Prometheus metrics (10 fields), integrated into VLLMMarkerMonitor for self-health observability
- **Files changed**:
  - `pkg/aimon/common/metrics_registry.go` — Added AgentSelfMetrics struct (10 fields), NewAgentSelfMetrics() constructor with namespace `loxilb_agent` and subsystem `monitor`, Collectors() method returning all 10 collectors
  - `pkg/aimon/common/metrics_registry_test.go` — New test file with TestAgentSelfMetrics_AllCollectors (field non-nil validation, collector count >= 10, registration without conflict, label exercise, gathered metric name verification)
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — Added `selfMetrics` field + `lastTimedOut` tracking field; Initialize() creates selfMetrics; readEvents() instruments EventsReceivedTotal, LastEventTimestamp, ParseErrorsTotal, EventsDroppedTotal, RingbufReconnectsTotal; AttachProbes() instruments UprobeAttachErrors per symbol; periodicCleanup() sets ActivePIDs, ActiveRequests gauges and computes CorrelatorEvictions + RingbufBPFDropsTotal deltas; GetMetrics() appends selfMetrics.Collectors()
- **Learnings:**
  - Prometheus subsystem field generates metric names as `{namespace}_{subsystem}_{name}` — e.g., `loxilb_agent_monitor_events_received_total` from namespace=loxilb_agent, subsystem=monitor, name=events_received_total
  - Delta-based counter tracking pattern: store last snapshot in atomic uint64, compute delta on each tick, call `.Add(float64(delta))` — used for both CorrelatorEvictions (from GetStatistics().timedOut) and RingbufBPFDropsTotal (from readBPFDropCounter)
  - selfMetrics is separate from VLLMMetrics (not embedded) — GetMetrics() appends selfMetrics.Collectors() to m.metrics.AllCollectors() result, keeping framework metrics and self-health metrics decoupled
  - Nil-guard selfMetrics in all instrumentation sites since it's initialized in Initialize() but methods may be called in test scenarios without full initialization
---

## 2026-02-26 - US-404
- **What was implemented**: Grafana dashboard JSON for agent self-health metrics (AgentSelfMetrics from US-403)
- **Files changed**:
  - `monitoring/grafana/dashboards/agent-health.json` — New dashboard with 9 panels (4 stat, 5 timeseries) covering all US-403 self-health metrics, plus 3 annotation-based alert thresholds
- **Dashboard panels**:
  - Monitor Liveness (stat + timeseries): `(time() * 1e9 - last_event_timestamp_ns) / 1e9`
  - Active PIDs (stat): `active_pids{framework='vllm'}`
  - Active Requests (stat): `active_requests{framework='vllm'}`
  - Reconnect Events 5m (stat): `increase(ringbuf_reconnects_total[5m])`
  - Event Throughput (timeseries): `rate(events_received_total[1m])`
  - Go-Side Drop Rate (timeseries): `rate(events_dropped_total[1m])`
  - BPF-Side Drop Rate (timeseries): `rate(ringbuf_bpf_drops_total[1m])`
  - Parse Error Rate (timeseries): `rate(parse_errors_total[1m])`
- **Alert annotations**:
  - Drop rate > 10/min = orange warning
  - Any BPF-side drop = red critical
  - Last event age > 60s = red critical
- **Learnings:**
  - Grafana annotations (not wired alerts) are set via the `annotations.list[]` array with `expr`, `iconColor`, and `titleFormat` — they overlay on all timeseries panels automatically without per-panel configuration
  - Reconnect metric uses only `instance` label (no `framework`) since ring buffer reconnection is eBPF infrastructure-level, not framework-specific — dashboard query must omit `framework` filter for this metric
  - Existing dashboards use `schemaVersion: 38`, `datasource uid: "prometheus"`, and `refresh: "5s"` — matching these ensures consistent behavior with Grafana 10.2.2 in docker-compose
  - Dashboard provisioning auto-loads all JSON files from `/var/lib/grafana/dashboards` — no need to modify `dashboards.yml` or `docker-compose.yml` to include new dashboards
  - The `thresholdsStyle.mode: "line+area"` on timeseries panels visually highlights when values cross alert thresholds directly in the graph, complementing the annotation overlays
---

