[PRD]
# PRD: vLLM Monitor — Stability, Cross-Layer Correlation & Ring Buffer Resilience

## System Architecture (Shared Context)

The loxilb-ebpf-agent is a two-layer observability system for AI inference workloads.

**Layer 1 — eBPF Kernel Space** (`gpu-ebpf/`): kprobe/uprobe BPF programs write events
to ring buffers and per-CPU maps. Compiled with Clang into BPF object files, loaded via
libbpf (`gpu-ebpf/kernel/libgpudp.a`), and accessed from Go through a CGO bridge.

**Layer 2 — Go Control Plane** (`pkg/`): collects and correlates events from three
independent sources:

```
┌──────────────────────────────────────────────────────────────────────┐
│  pkg/aimon/vllm/VLLMMarkerMonitor   (vLLM uprobe ring buffer)        │
│  pkg/gpumon/                         (CUDA uprobe ring buffer)       │
│  pkg/commonmon/                      (TCP kprobe ring buffer)        │
└──────────────────────────────────────────────────────────────────────┘
         │ Isolated silos today — goal is to join them
         ▼
┌──────────────────────────────────────────────────────────────────────┐
│  pkg/aimon/common/EventCorrelator   (per-request lifecycle)          │
│  pkg/aimon/common/CrossLayerCorrelator  (NEW: CUDA + TCP attribution)│
│  pkg/aimon/common/AgentSelfMetrics      (NEW: operational health)    │
└──────────────────────────────────────────────────────────────────────┘
         │ Prometheus :9090/metrics
         ▼
    loxilb load balancer (GPU-aware routing)
```

The key source files for this PRD are:
- `pkg/aimon/vllm/vllm_marker_monitor.go` — main monitor (928 lines)
- `pkg/aimon/common/event_correlator.go` — request lifecycle correlator
- `pkg/aimon/common/metrics_registry.go` — Prometheus metric definitions
- `gpu-ebpf/headers/ai_framework_common.bpf.h` — shared BPF ↔ Go struct layout
- `pkg/gpumon/cuda_types.go` — CUDA trace event types

---

## Phase Goals

This PRD covers three independent but related workstreams:

1. **Stability (Bug Fixes)** — Seven correctness and reliability bugs that make the
   monitor unsafe for production multi-process vLLM deployments
2. **Cross-Layer Correlation** — Join CUDA GPU events and TCP network events to
   individual vLLM inference requests tracked by `EventCorrelator`
3. **Ring Buffer Resilience** — Automatic recovery from BPF ring buffer failures and
   self-health Prometheus metrics so operators can distinguish "vLLM idle" from
   "agent broken"

---

## Quality Gates

These commands must pass for every user story before it is considered complete:

```bash
make build          # Go + eBPF + CGO compile, no new warnings or errors
go test ./...       # All unit tests green (including new tests added by the story)
```

For stories that add Prometheus metrics, also verify:

```bash
# After starting the agent, check all new metrics appear with correct labels
curl -s http://localhost:9090/metrics | grep loxilb_agent_monitor_
```

## Remote Validation Gate (remoteValidation: true)

> **This PRD requires remote execution.** The JSON field `qualityGates.remoteValidation`
> is set to `true`. This section defines binding enforcement rules for the agent.

**Every acceptance criterion that contains `./scripts/remote-gate.sh ...` MUST be
executed as an actual shell command.** This is not optional and cannot be skipped.

### Rules

1. **Execute, don't describe.** If an AC says
   `./scripts/remote-gate.sh 'go test ./pkg/aimon/vllm/ -run TestParse -v'`,
   you MUST run that exact command via Bash and wait for its output.

2. **No local substitutes.** `GOOS=linux go test -c`, `go vet`, and similar
   local checks do **not** satisfy a `remote-gate.sh` AC. They may be run
   *in addition to* the remote gate, but never *instead of* it.

3. **Fix and re-run on failure.** If a remote-gate command fails, fix the
   implementation and re-run until it returns exit code 0.

4. **Mandatory final check.** Before signalling `<promise>COMPLETE</promise>`,
   confirm that every `./scripts/remote-gate.sh` AC in the current story has
   been run and returned exit code 0.

### Required Commands (apply to every story in this PRD)

```bash
./scripts/remote-gate.sh 'make build'      # full build must pass on remote
./scripts/remote-gate.sh 'go test ./...'   # all tests must pass on remote
```

Per-story remote-gate ACs are listed in each story's Acceptance Criteria section
and must be run in addition to the two commands above.

---

## User Stories

---

### US-201: BPF Header Payload Offset Verification

**Description:** As a developer, I want a verified `aiEventHeaderSize` constant that
matches the C BPF struct layout so that all event parsing never silently reads wrong
bytes due to an incorrect hardcoded offset.

**Acceptance Criteria:**
- [ ] Create `gpu-ebpf/utils/check_sizes.c` that prints
  `sizeof(ai_event_header)` and `offsetof(ai_framework_event, payload)` using the
  actual header `gpu-ebpf/headers/ai_framework_common.bpf.h`
- [ ] Add `check-sizes` target to `gpu-ebpf/Makefile`:
  ```makefile
  check-sizes:
  	gcc -I headers/ utils/check_sizes.c -o /tmp/check_sizes && /tmp/check_sizes
  ```
- [ ] Create `pkg/aimon/vllm/parse_test.go` with `TestParseEventRequestArrive` that
  constructs a synthetic binary blob (24-byte header + known payload) and calls
  `parseEvent`; asserts `RequestIDHigh`, `RequestIDLow`, and `PromptTokens` fields
  parse correctly
- [ ] Replace the comment `// Header is 24 bytes: 8+4+4+1+1+1+1+4 = 24` (line ~576
  of `vllm_marker_monitor.go`) with a compile-time verified constant using
  `unsafe.Sizeof` — **not** a raw integer literal:
  ```go
  // aiEventHeaderSize is the on-wire size of ai_event_header.
  // Derived from the Go struct at compile time — no magic number.
  // Cross-check with C: make check-sizes confirms sizeof(struct ai_event_header).
  const aiEventHeaderSize = int(unsafe.Sizeof(EventHeader{}))
  ```
  Import `unsafe` if not already present; `unsafe.Sizeof` is a compile-time constant
  expression — it does not call into the runtime.
- [ ] Replace all uses of the literal `payloadOffset := 24` in `parseEvent` with
  `payloadOffset := aiEventHeaderSize`
- [ ] Add `TestParseEventAllTypes` that verifies non-zero payload fields for at least
  `AIEventScheduleEnd`, `AIEventPrefillEnd`, `AIEventDecodeEnd`, and
  `AIEventKVCacheAlloc`
- [ ] `go test ./pkg/aimon/vllm/ -run TestParse -v` passes on the remote testbed

---

### US-202: Per-PID Uprobe Link Management

**Description:** As the monitoring agent, I want uprobe links tracked per-PID so that
detaching from one exited vLLM worker process does not silently destroy monitoring for
all other running workers.

**Acceptance Criteria:**
- [ ] Change `VLLMMarkerMonitor.links` from `[]link.Link` to `map[int][]link.Link`
  in `pkg/aimon/vllm/vllm_marker_monitor.go`
- [ ] Initialize `links` as `make(map[int][]link.Link)` in `NewVLLMMarkerMonitor`
- [ ] In `AttachProbes(pid)`: collect all successfully attached links in a local slice
  `pidLinks []link.Link`, then assign `m.links[pid] = pidLinks` at the end;
  log `"[vllm-marker-monitor] Attached %d uprobes to PID %d"` using `len(pidLinks)`
- [ ] In `DetachProbes(pid)`: close and delete only `m.links[pid]`; links for other
  PIDs remain untouched; delete from `m.attachedPIDs[pid]` after closing
- [ ] In `Stop()`: iterate `for pid, pidLinks := range m.links` to close all remaining
  links; reset `m.links = make(map[int][]link.Link)` after
- [ ] Unit test `TestDetachProbes_DoesNotAffectOtherPIDs`: create two fake PID entries
  in `m.links`, call `DetachProbes(pid1)`, assert `m.links[pid2]` still has its links
  and `m.links[pid1]` is absent
- [ ] Unit test `TestStop_ClosesAllPIDLinks`: populate `m.links` with two PIDs, call
  `Stop()`, assert `len(m.links) == 0`

---

### US-203: Graceful Shutdown WaitGroup

**Description:** As a platform engineer, I want `Stop()` to wait for all three
background goroutines (`readEvents`, `processEvents`, `periodicProcessDiscovery`) to
finish before closing eBPF resources so that there are no goroutine leaks or
use-after-free panics.

**Acceptance Criteria:**
- [ ] Add `wg sync.WaitGroup` field to `VLLMMarkerMonitor` struct
- [ ] In `Start()`, call `m.wg.Add(3)` before launching goroutines; each goroutine
  calls `defer m.wg.Done()` as its first statement
- [ ] Remove `defer close(m.doneCh)` from `readEvents`; `doneCh` can be retired or
  repurposed as a secondary signal
- [ ] In `Stop()`, replace `select { case <-m.doneCh ... }` with:
  ```go
  waitCh := make(chan struct{})
  go func() { m.wg.Wait(); close(waitCh) }()
  select {
  case <-waitCh:
  case <-time.After(5 * time.Second):
      log.Printf("[vllm-marker-monitor] Stop timed out waiting for goroutines")
  }
  ```
- [ ] eBPF resource cleanup (`m.ringBuf.Close()`, link closes, `m.collection.Close()`)
  only happens **after** the `wg.Wait()` / timeout block
- [ ] Add `goleak` as a test dependency (`go get github.com/uber-go/goleak`); add
  `TestVLLMMarkerMonitorStop_NoLeaks` with `defer goleak.VerifyNone(t)` that starts
  and stops the monitor with a mock ring buffer
- [ ] `go test ./pkg/aimon/vllm/ -run TestStop -race -v` passes with no data-race
  warnings

---

### US-204: Re-Start After Stop Channel Recreation

**Description:** As a platform engineer upgrading the agent without a process restart,
I want `Stop()` followed by `Start()` to succeed without panicking on a closed channel.

> **Architectural Note:** `Stop()` is a destructor — it must only **tear down** state,
> never allocate new state. Recreating channels inside `Stop()` wastes memory if
> `Start()` is never called again and inverts the Go ownership contract.
> Channel creation belongs exclusively in `Start()`.

**Acceptance Criteria:**
- [ ] `Stop()` only tears down state after goroutines finish and eBPF resources are
  released — it **never** calls `make(chan struct{})`:
  - `close(m.stopCh)` then set `m.stopCh = nil`
  - Set `m.ringBuf = nil`, `m.collection = nil`
  - Set `m.initialized = false`, `m.running = false`
- [ ] At the **top of `Start()`**, before `m.wg.Add(...)` and goroutine launches,
  recreate the channels:
  ```go
  m.stopCh = make(chan struct{})
  m.doneCh = make(chan struct{})
  ```
- [ ] `Start()` guards against double-start: `if m.running { return nil }` before
  channel recreation
- [ ] Unit test `TestVLLMMarkerMonitorRestartSafe`: calls `Start()` → `Stop()` →
  `Start()` with a mock ring buffer; asserts no panic and second `Start()` returns nil
- [ ] Second `Start()` successfully calls `Initialize()` and `LoadEBPFPrograms()` again
- [ ] `go test ./pkg/aimon/vllm/ -run TestRestart -v` passes

---

### US-205: EventType Enum Completeness

**Description:** As a developer, I want the Go `EventType` constants in
`pkg/aimon/common/` to mirror the complete set defined in
`gpu-ebpf/headers/ai_framework_common.bpf.h` so that new event types never silently
fall through the default case.

**Acceptance Criteria:**
- [ ] Audit all `AI_EVENT_*` defines in `ai_framework_common.bpf.h` (currently:
  REQUEST_ARRIVE=1, REQUEST_COMPLETE=2, REQUEST_PREEMPT=3, REQUEST_ERROR=4,
  BATCH_START=10, BATCH_END=11, SCHEDULE_START=12, SCHEDULE_END=13,
  INFERENCE_START=20, INFERENCE_END=21, PREFILL_START=22, PREFILL_END=23,
  DECODE_START=24, DECODE_END=25, FORWARD_START=26, FORWARD_END=27,
  ATTENTION_START=28, ATTENTION_END=29, KV_CACHE_ALLOC=30, KV_CACHE_FREE=31,
  KV_CACHE_HIT=32, SAMPLE_START=40, SAMPLE_END=41, DRAFT_START=45, DRAFT_END=46)
- [ ] Add any missing constants to `pkg/aimon/common/monitor_interface.go` or a new
  `pkg/aimon/common/event_types.go`; constants must exactly match the C `#define` values
- [ ] In `parseEvent()` and `ProcessEvent()`: add a `default: log.Printf(...)` or
  `default: atomic.AddUint64(&m.parseErrors, 1)` branch so unknown event types are
  counted, not silently ignored
- [ ] Add `pkg/aimon/vllm/eventtype_test.go` with `TestEventTypeValues` that asserts
  each constant equals the expected integer value (prevents future drift)
- [ ] `go test ./pkg/aimon/... -run TestEventType -v` passes

---

### US-206: CleanupStale Periodic Goroutine + O(1) FIFO Eviction

**Description:** As a production operator, I want stale request states to be evicted
on a regular schedule so that memory does not grow unboundedly under high request rates,
and I want `evictOldest` to use a FIFO queue rather than a full O(n) scan so that
eviction is O(1) and does not require index bookkeeping.

> **Architectural Note:** `container/heap` was rejected because it requires tracking
> each item's array index and updating it on every swap. Without removing completed
> requests from the heap the heap grows without bound (memory leak); with removal it
> requires O(n) search. Since requests arrive chronologically a FIFO queue gives O(1)
> both for eviction (pop front) and for removal on completion (via stored pointer).
> Lazy deletion (skip popped items that are no longer in `requests`) handles the
> rare race where an item was already completed before eviction runs.

**Acceptance Criteria:**
- [ ] Add `periodicCleanup(ctx context.Context)` goroutine to `VLLMMarkerMonitor` that
  calls `m.correlator.CleanupStale()` every `m.cleanupInterval` (default: 60s)
- [ ] Add `cleanupInterval time.Duration` field to `VLLMMarkerMonitor`; default 60s;
  configurable via `VLLMMarkerMonitorConfig`
- [ ] Wire `periodicCleanup` into `Start()` as the 4th goroutine (update `wg.Add(3)`
  to `wg.Add(4)`)
- [ ] Replace the O(n) `evictOldest` in `EventCorrelator.handleRequestArrive` with a
  `container/list`-based FIFO arrival queue; add field `arrivalQueue *list.List` to
  `EventCorrelator`; add field `queueElem *list.Element` to `RequestState`
- [ ] In `handleRequestArrive`: push `requestID` string to back of `arrivalQueue`;
  store the returned `*list.Element` in `state.queueElem`
- [ ] In `handleRequestComplete` (and `CleanupStale`): call
  `m.arrivalQueue.Remove(state.queueElem)` before deleting from `requests` map —
  this is the critical step that prevents memory leak on the happy path
- [ ] `evictOldest` pops `arrivalQueue.Front()` (O(1)); if the popped request ID no
  longer exists in `requests` (already completed), simply discard and pop again
  (lazy deletion handles the race without index bookkeeping)
- [ ] Add `EventCorrelator.lastEvictedCount uint64` field; `evictOldest` increments it
- [ ] `GetStatistics()` returns `lastEvictedCount` as the fourth return value
  (currently returns `timedOutRequests`; rename or add a 5th value)
- [ ] Unit test `TestCleanupStale_RemovesOldRequests`: inserts 10 requests with
  `ArriveTime` backdated by 10 minutes, calls `CleanupStale()`, asserts all 10 removed
- [ ] Unit test `TestEvictOldest_NoLeakOnCompletion`: complete a request normally then
  call `evictOldest`; assert `arrivalQueue.Len() == 0` (completed request was removed)
- [ ] Benchmark `BenchmarkEvictOldest`: `go test -bench=BenchmarkEvict ./pkg/aimon/common/`
  with 10,000 active requests; FIFO queue eviction must complete in <1ms

---

### US-207: MonitorRegistry Thread Safety

**Description:** As the agent runtime, I want the `MonitorRegistry` (if it exists) to be
safe for concurrent access from the HTTP handler, the start/stop loop, and the process
discovery goroutine.

**Acceptance Criteria:**
- [ ] Audit all global or shared monitor registries in `pkg/aimon/` and `pkg/gpumon/`
  for map reads/writes without a lock
- [ ] Wrap any unprotected `map[string]FrameworkMonitor` or equivalent with `sync.RWMutex`
- [ ] Add `TestMonitorRegistry_ConcurrentAccess` using `go test -race` that registers,
  looks up, and unregisters monitors from 10 concurrent goroutines
- [ ] `go test ./pkg/aimon/... -race -count=3` passes with no race detector warnings
- [ ] Document the locking conventions in a comment above the registry struct

---

### US-301: RequestState Phase Windows and CUDA Phase Stats

**Description:** As the correlation engine, I want `RequestState` to track time windows
for prefill and decode phases and accumulate CUDA statistics so that cross-layer events
can be attributed to specific inference phases.

**Acceptance Criteria:**
- [ ] Add `TimeWindow` struct to `pkg/aimon/common/event_correlator.go`:
  ```go
  type TimeWindow struct {
      StartNs uint64
      EndNs   uint64
  }
  func (w TimeWindow) ContainsNs(tsNs uint64) bool {
      return w.EndNs > 0 && tsNs >= w.StartNs && tsNs <= w.EndNs
  }
  ```
- [ ] Add `CUDAPhaseStats` struct with fields: `PrefillMemAllocBytes`, `DecodeMemAllocBytes`,
  `PrefillKernelCount`, `DecodeKernelCount`, `PrefillKernelNs`, `DecodeKernelNs`
- [ ] Add `NetworkStats` struct with fields: `SrcAddr string`, `DstAddr string`,
  `BytesReceived uint64`, `BytesSent uint64`, `RTTUs uint32`, `Retransmits uint32`
- [ ] Add to `RequestState`: `PrefillWindow TimeWindow`, `DecodeWindows []TimeWindow`,
  `CUDA CUDAPhaseStats`, `Network NetworkStats`, `currentPhase string`
- [ ] In `handlePrefillStart`: set `state.currentPhase = "prefill"` and
  `state.PrefillWindow.StartNs = event.TimestampNs`
- [ ] In `handlePrefillEnd`: set `state.currentPhase = ""` and
  `state.PrefillWindow.EndNs = event.TimestampNs`
- [ ] In `handleDecodeStart`: set `state.currentPhase = "decode"` and
  `state.DecodeWindows = append(state.DecodeWindows, TimeWindow{StartNs: event.TimestampNs})`
- [ ] In `handleDecodeEnd`: close the last decode window:
  `state.DecodeWindows[len-1].EndNs = event.TimestampNs`; set `state.currentPhase = ""`
- [ ] Add `pidIndex map[uint32]map[string]*RequestState` as a secondary index to
  `EventCorrelator`; initialized in `NewEventCorrelator()`; maintained in lock-step
  with the primary `requests` map:
  - `handleRequestArrive`: `pidIndex[pid][requestID] = state`
  - `handleRequestComplete` and `CleanupStale`: `delete(pidIndex[pid], requestID)`;
    if `len(pidIndex[pid]) == 0` then `delete(pidIndex, pid)` to reclaim memory
- [ ] Add `LookupActiveRequestForPID(pid uint32, tsNs uint64) *RequestState` to
  `EventCorrelator`; acquires RLock; looks up `pidIndex[pid]` first (O(1)) then
  scans only that PID's typically 1–3 requests for the phase window that
  `ContainsNs(tsNs)` — **no full scan** of all active requests across all PIDs;
  returns most-recently-arrived request for that PID as fallback
- [ ] Unit tests: `TestTimeWindow_ContainsNs`, `TestRequestState_PhaseWindows`,
  `TestLookupActiveRequestForPID_HitsCorrectWindow`,
  `TestPIDIndex_CleanedUpOnCompletion` (assert `pidIndex` entry removed after complete)
- [ ] `go test ./pkg/aimon/common/ -run TestTimeWindow -v` passes

---

### US-302: CrossLayerCorrelator — Standalone Orchestrator

**Description:** As the monitoring integration layer, I want a `CrossLayerCorrelator`
that is a **standalone orchestrator** decoupled from any framework-specific monitor,
so that adding a `TritonMarkerMonitor` in future does not require duplicating CUDA/TCP
attribution logic into every monitor.

> **Architectural Note:** The original design injected `cudaEventCh`/`netEventCh`
> directly into `VLLMMarkerMonitor.processEvents()`, making it a "God Object" that
> knows about GPU and network layers. The correct pattern is: each framework monitor
> exposes a read-only event channel (`EventCh()`) and the `CrossLayerCorrelator`
> orchestrates all three in its own goroutine. `VLLMMarkerMonitor` stays clean and
> knows only about vLLM events.

**Acceptance Criteria:**
- [ ] Create `pkg/aimon/common/cross_layer_correlator.go` with `//go:build linux`
- [ ] `CrossLayerCorrelator` struct:
  ```go
  type CrossLayerCorrelator struct {
      correlator   *EventCorrelator
      vllmEventCh  <-chan AIFrameworkEvent
      cudaEventCh  <-chan gpumon.CUDATraceEvent
      netEventCh   <-chan commonmon.NetTCPEvent
      metrics      *CrossLayerMetrics
      stopCh       chan struct{}
      wg           sync.WaitGroup
      // atomic counters
      cudaAttributed, cudaMissed, netAttributed, netMissed uint64
  }
  ```
- [ ] `NewCrossLayerCorrelator(correlator *EventCorrelator, metrics *CrossLayerMetrics) *CrossLayerCorrelator`
- [ ] `SetVLLMEventChannel(ch <-chan AIFrameworkEvent)` — called by wiring code in `main`
- [ ] `SetCUDAEventChannel(ch <-chan gpumon.CUDATraceEvent)`
- [ ] `SetNetworkEventChannel(ch <-chan commonmon.NetTCPEvent)`
- [ ] `Start(ctx context.Context)` launches a single goroutine `run()` with
  `wg.Add(1)` / `defer wg.Done()`
- [ ] `Stop()` closes `stopCh`, waits on `wg.Wait()` with 5s timeout
- [ ] `run()` select loop:
  ```go
  select {
  case ev, ok := <-c.vllmEventCh:
      if ok { c.handleVLLMEvent(ev) }  // emit cross-layer histograms on RequestComplete
  case cudaEv, ok := <-c.cudaEventCh:
      if ok { c.attributeCUDA(cudaEv) }
  case netEv, ok := <-c.netEventCh:
      if ok { c.attributeNet(netEv) }
  case <-ctx.Done():
      return
  case <-c.stopCh:
      return
  }
  ```
  Nil channel cases are never selected — no guards needed.
- [ ] `attributeCUDA`: calls `correlator.LookupActiveRequestForPID`; on match updates
  `state.CUDA` fields under write lock; discriminates `CUDAEventMalloc`/`MallocAsync`
  vs `CUDAEventKernelLaunch`; on miss increments `cudaMissed`
- [ ] `attributeNet`: same lookup; fills `state.Network.BytesReceived`, `BytesSent`,
  `RTTUs`; on miss increments `netMissed`
- [ ] `handleVLLMEvent`: on `AIEventRequestComplete` reads `state.CUDA` and emits
  cross-layer histograms to `metrics`
- [ ] `GetStatistics() (cudaHit, cudaMiss, netHit, netMiss uint64)`
- [ ] Create `pkg/aimon/common/cross_layer_correlator_test.go`:
  - `TestAttributeCUDA_Hit`: request in prefill + CUDA malloc → `PrefillMemAllocBytes > 0`
  - `TestAttributeCUDA_Miss`: no active request → nil return + `cudaMissed == 1`
  - `TestAttributeNet_Hit`
  - `TestCrossLayerCorrelator_StartStop`: assert no goroutine leak via `goleak`
- [ ] `go test ./pkg/aimon/common/ -run TestAttribute -v` passes

---

### US-303: VLLMMarkerMonitor Event Channel Exposure

**Description:** As the monitoring wiring layer, I want `VLLMMarkerMonitor` to expose
a read-only event channel so that the `CrossLayerCorrelator` orchestrator can subscribe
to vLLM events **without** the monitor knowing anything about CUDA or TCP.

> **Architectural Note:** `VLLMMarkerMonitor` must remain a single-responsibility
> component: it reads from the eBPF ring buffer and emits vLLM framework events.
> No CUDA or TCP channel fields are added to it. The `CrossLayerCorrelator` is the
> subscriber; the monitor is the publisher.

**Acceptance Criteria:**
- [ ] `VLLMMarkerMonitor` gains an internal buffered channel
  `outEventCh chan AIFrameworkEvent` (buffer size: 1,000 — FR-204 constant) populated
  inside `processEvents()` after `m.correlator.ProcessEvent(event)` returns
  `AIEventRequestComplete`
- [ ] Add public method `EventCh() <-chan AIFrameworkEvent` that returns `m.outEventCh`
  (read-only view); wiring code in `main` passes this to
  `crossCorrelator.SetVLLMEventChannel(monitor.EventCh())`
- [ ] `VLLMMarkerMonitor` does **not** import `gpumon` or `commonmon` packages — no
  CUDA/TCP types inside the vLLM monitor; enforced by `go build ./pkg/aimon/vllm/` not
  transitively pulling in GPU/network packages
- [ ] Emit to `outEventCh` is non-blocking: `select { case m.outEventCh <- event: default: m.selfMetrics.EventsDroppedTotal.Inc() }`
- [ ] `Stop()` drains and closes `outEventCh` after `wg.Wait()` so the orchestrator's
  channel range loop terminates
- [ ] Unit test `TestVLLMMarkerMonitor_EventChPublishes`: call `ProcessEvent` with a
  mock `RequestComplete` event; assert one item is received from `EventCh()`
- [ ] Unit test `TestProcessEvents_NoCUDAImport`: `go list -deps ./pkg/aimon/vllm/ |
  grep gpumon` returns empty (build-level separation check)
- [ ] `go test ./pkg/aimon/vllm/ -run TestVLLMMarkerMonitor_EventCh -v` passes

---

### US-304: Cross-Layer Prometheus Metrics

**Description:** As a platform operator, I want per-request CUDA and network statistics
exposed as Prometheus histograms so that I can build Grafana dashboards correlating GPU
memory usage and network I/O to inference request lifecycle.

**Acceptance Criteria:**
- [ ] Add to `pkg/aimon/common/metrics_registry.go` a new `CrossLayerMetrics` struct:
  ```go
  type CrossLayerMetrics struct {
      PrefillCUDAAllocBytes   *prometheus.HistogramVec  // labels: instance, device_id
      DecodeCUDAAllocBytes    *prometheus.HistogramVec
      PrefillCUDAKernels      *prometheus.HistogramVec
      RequestNetBytesReceived *prometheus.HistogramVec
      RequestNetBytesSent     *prometheus.HistogramVec
      CUDAAttributionHits     *prometheus.CounterVec    // labels: instance
      CUDAAttributionMisses   *prometheus.CounterVec
  }
  ```
- [ ] Implement `NewCrossLayerMetrics() *CrossLayerMetrics` with namespace
  `loxilb_vllm` and appropriate histogram buckets (memory: powers of 2 from 1MB to
  64GB; kernels: 1..1000 logarithmic)
- [ ] Add `CrossLayer *CrossLayerMetrics` to `VLLMMetrics` struct; initialize in
  `NewVLLMMetrics()`
- [ ] `GetMetrics()` returns cross-layer collectors via `AllCollectors()`
- [ ] `go test ./pkg/aimon/common/ -run TestNewCrossLayerMetrics -v` passes
- [ ] After starting agent with a vLLM workload and injected CUDA channel, verify:
  ```bash
  curl -s http://localhost:9090/metrics | grep loxilb_vllm_prefill_cuda_alloc_bytes
  ```
  returns at least one histogram bucket line

---

### US-401: Ring Buffer Error Classification and Reconnect

**Description:** As the agent runtime, I want the ring buffer reader to classify errors
as transient (retry with backoff) or fatal (trigger reconnect), and to automatically
recreate the ring buffer reader without restarting the process.

**Acceptance Criteria:**
- [ ] In `readEvents()`, replace the `continue` after non-`ErrClosed` errors with error
  classification:
  - If `errors.Is(err, io.EOF)` or repeated errors within 1 second: enter backoff
    (50ms, 500ms, 5s)
  - If backoff exceeded `maxReconnectAttempts` (default: 3): call `reconnectRingBuffer()`
  - If `reconnectRingBuffer()` returns false: log fatal, return from goroutine
- [ ] Implement `reconnectRingBuffer(ctx context.Context, cooldown time.Duration) bool`:
  - Closes and nils `m.ringBuf` under write lock
  - Attempts `ringbuf.NewReader(m.collection.Maps["vllm_marker_events"])` (cheap path)
  - **Do not** fall back to full eBPF ELF reload: calling `loadEBPFProgramsLocked()`
    destroys all existing BPF maps (including `agent_stats` drop counters from US-402
    and any active PID tracking maps in the kernel), causing silent unrecoverable data
    loss. This is a stateful monitoring agent — map state must never be silently wiped.
  - If `ringbuf.NewReader` fails (BPF map itself is gone): return `false`; the caller
    logs a fatal error and the goroutine exits cleanly, allowing Kubernetes/systemd
    to restart the pod with fresh eBPF state
  - Returns `true` on successful reader-only recreation; `false` only if the ring
    buffer BPF map handle is gone (correct signal for pod restart)
- [ ] Add `ringbufReconnects uint64` atomic counter to `VLLMMarkerMonitor`
- [ ] Add `maxReconnectAttempts int` configurable field (default: 3) to
  `VLLMMarkerMonitorConfig`
- [ ] Unit test `TestReadEvents_Reconnects`: inject a fake ring buffer that returns
  errors N times then succeeds; assert `ringbufReconnects == 1` and events flow again
- [ ] `go test ./pkg/aimon/vllm/ -run TestReadEvents -v` passes

---

### US-402: BPF-Side Drop Counter

**Description:** As a platform operator, I want to know when the kernel BPF ring buffer
drops events (producer overflow) so that I can diagnose sampling gaps separate from
Go-side channel drops.

**Acceptance Criteria:**
- [ ] Add `agent_stats` BPF array map to `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c`
  (or equivalent BPF source file):
  ```c
  struct {
      __uint(type, BPF_MAP_TYPE_ARRAY);
      __uint(max_entries, 4);
      __type(key, __u32);
      __type(value, __u64);
  } agent_stats SEC(".maps");
  // key=0: events submitted; key=1: events dropped (ring full)
  ```
- [ ] On `bpf_ringbuf_submit` failure: increment `agent_stats[1]` via
  `__sync_fetch_and_add`
- [ ] Add `readBPFDropCounter() uint64` method to `VLLMMarkerMonitor` that reads
  `agent_stats[1]` via `ebpf.Map.Lookup`
- [ ] In `periodicCleanup()` tick: read BPF drop counter; emit delta to
  `selfMetrics.RingbufBPFDropsTotal`
- [ ] `make build` succeeds with the new BPF map (confirmed by `make check-sizes`)
- [ ] Unit test `TestReadBPFDropCounter_ReturnsZero`: with a freshly loaded map,
  counter starts at 0

---

### US-403: Agent Self-Health Prometheus Metrics

**Description:** As a platform operator, I want the vLLM monitor to expose its own
operational state as Prometheus metrics so that I can alert on agent failures and
distinguish "vLLM idle" from "agent broken" in Grafana dashboards.

**Acceptance Criteria:**
- [ ] Add `AgentSelfMetrics` struct to `pkg/aimon/common/metrics_registry.go`:
  ```go
  type AgentSelfMetrics struct {
      EventsReceivedTotal     *prometheus.CounterVec   // labels: instance, framework
      EventsDroppedTotal      *prometheus.CounterVec
      ParseErrorsTotal        *prometheus.CounterVec
      RingbufReconnectsTotal  *prometheus.CounterVec   // labels: instance
      RingbufBPFDropsTotal    *prometheus.CounterVec   // labels: instance, framework
      ActivePIDs              *prometheus.GaugeVec     // labels: instance, framework
      ActiveRequests          *prometheus.GaugeVec
      UprobeAttachErrors      *prometheus.CounterVec   // labels: instance, symbol
      CorrelatorEvictions     *prometheus.CounterVec   // labels: instance, framework
      LastEventTimestamp      *prometheus.GaugeVec     // Unix ns of last event
  }
  ```
- [ ] Implement `NewAgentSelfMetrics() *AgentSelfMetrics` with namespace
  `loxilb_agent` and metric name prefix `monitor_`
- [ ] Add `selfMetrics *common.AgentSelfMetrics` field to `VLLMMarkerMonitor`;
  initialize in `Initialize()`
- [ ] In `readEvents()`: on each successful `Read()` call
  `m.selfMetrics.EventsReceivedTotal.WithLabelValues(m.instance, "vllm").Inc()` and
  update `LastEventTimestamp` with `time.Now().UnixNano()`
- [ ] On Go-side dropped event: call `m.selfMetrics.EventsDroppedTotal.Inc()`
- [ ] On parse error: call `m.selfMetrics.ParseErrorsTotal.Inc()`
- [ ] On reconnect: call `m.selfMetrics.RingbufReconnectsTotal.Inc()`
- [ ] On uprobe attach failure per symbol: call
  `m.selfMetrics.UprobeAttachErrors.WithLabelValues(m.instance, target.funcName).Inc()`
- [ ] In `periodicCleanup()` tick:
  - Set `ActivePIDs` to `len(m.attachedPIDs)`
  - Set `ActiveRequests` to `m.correlator.GetActiveRequests()`
  - Compute `timedOut` delta from `GetStatistics()` and call `CorrelatorEvictions.Add`
- [ ] `GetMetrics()` includes `selfMetrics` collectors via `AllCollectors()`
- [ ] Verify after starting agent:
  ```bash
  curl -s http://localhost:9090/metrics | grep loxilb_agent_monitor_events_received_total
  ```
- [ ] All new metric names listed in `pkg/aimon/common/metrics_registry_test.go`
  `TestAgentSelfMetrics_AllCollectors` which asserts `len(collectors) >= 10`

---

### US-404: Agent Health Grafana Dashboard

**Description:** As a platform operator, I want a Grafana dashboard JSON for the agent
self-health metrics so that I can immediately visualize operational health after
deploying the new metrics.

**Acceptance Criteria:**
- [ ] Create `monitoring/grafana/dashboards/agent-health.json` following the existing
  dashboard structure in `monitoring/grafana/dashboards/`
- [ ] Dashboard includes panels for:
  - Event throughput rate:
    `rate(loxilb_agent_monitor_events_received_total{framework="vllm"}[1m])`
  - Go-side drop rate:
    `rate(loxilb_agent_monitor_events_dropped_total{framework="vllm"}[1m])`
  - BPF-side drop rate:
    `rate(loxilb_agent_monitor_ringbuf_bpf_drops_total{framework="vllm"}[1m])`
  - Parse error rate: `rate(loxilb_agent_monitor_parse_errors_total{framework="vllm"}[1m])`
  - Active PIDs: `loxilb_agent_monitor_active_pids{framework="vllm"}`
  - Active Requests: `loxilb_agent_monitor_active_requests{framework="vllm"}`
  - Reconnect events (5m): `increase(loxilb_agent_monitor_ringbuf_reconnects_total[5m])`
  - Monitor liveness (last event age):
    `(time() * 1e9 - loxilb_agent_monitor_last_event_timestamp_ns{framework="vllm"}) / 1e9`
- [ ] Dashboard is loadable in the `monitoring/docker-compose.yml` Grafana instance:
  ```bash
  cd monitoring && ./start.sh
  # Then open http://localhost:3000 and verify dashboard loads
  ```
- [ ] Alert thresholds noted as Grafana annotations (not wired alerts):
  - Drop rate > 10/min → warning
  - Any BPF-side drop → critical
  - Last event age > 60s during expected traffic → critical

---

## Functional Requirements

- FR-201: All bug fixes are backwards-compatible; no changes to the public
  `FrameworkMonitor` interface in `pkg/aimon/common/monitor_interface.go`
- FR-202: `VLLMMarkerMonitorConfig` must be the single configuration entry point;
  no new command-line flags or global variables
- FR-203: Cross-layer correlation runs exclusively in the `CrossLayerCorrelator.run()`
  goroutine (US-302); `VLLMMarkerMonitor.processEvents()` does **not** import or handle
  CUDA/TCP event types — single-responsibility is enforced at the package import level
- FR-204: `VLLMMarkerMonitor.outEventCh` buffer size: 1,000 items; CUDA event channel
  buffer: 1,000 items; network event channel buffer: 500 items; all are documented
  constants in their respective owner files (monitor for `outEventCh`, orchestrator
  wiring in `main` for CUDA/TCP channels)
- FR-205: `CrossLayerCorrelator` must release `EventCorrelator` RLock before acquiring
  write lock when updating `state.CUDA` fields (must not hold RLock while requesting
  write lock — deadlock prevention)
- FR-206: All new Prometheus metrics use namespace `loxilb_agent` (self-health) or
  `loxilb_vllm` (cross-layer inference); no new namespaces
- FR-207: Ring buffer reconnect attempts use exponential backoff: 50ms, 500ms, 5s;
  after 3 failures the reader goroutine logs a fatal error and exits cleanly;
  **no eBPF ELF reload** — if the ring buffer BPF map is gone, pod restart is correct
- FR-208: `readBPFDropCounter()` uses `ebpf.Map.Lookup` (not `bpftool`); zero value
  returned if map is not available (graceful degradation)
- FR-209: All new Go files carry the Apache 2.0 license header
- FR-210: Import sections in new Go files: stdlib / external / internal (3 sections)
- FR-211: All `log.Printf` calls from new code use tag `[vllm-marker-monitor]`

---

## Non-Goals (Out of Scope)

- AMD ROCm or Intel Level-Zero cross-layer correlation (future work)
- Persistent storage of per-request cross-layer statistics (in-memory only)
- Distributed tracing (OpenTelemetry, Jaeger) integration
- High-availability ring buffer aggregation across multiple agent instances
- Grafana alert rule wiring (alerts are in annotations only for this PRD)
- Changes to the BPF uprobe programs themselves (only the Go layer and BPF map additions)

---

## New File Locations

| File | Description |
|------|-------------|
| `gpu-ebpf/utils/check_sizes.c` | C program to verify BPF struct sizes |
| `pkg/aimon/vllm/parse_test.go` | Event parsing tests |
| `pkg/aimon/vllm/eventtype_test.go` | EventType constant verification |
| `pkg/aimon/common/cross_layer_correlator.go` | Standalone CrossLayerCorrelator orchestrator (own goroutine; subscribes to vLLM, CUDA, TCP channels) |
| `pkg/aimon/common/cross_layer_correlator_test.go` | CrossLayerCorrelator tests |
| `monitoring/grafana/dashboards/agent-health.json` | Agent health Grafana dashboard |

---

## Technical Considerations

- **Per-CPU map aggregation**: `readBPFDropCounter` reads from a `BPF_MAP_TYPE_ARRAY`
  (not per-CPU); single atomic value in kernel space — no aggregation needed
- **`LookupActiveRequestForPID` performance**: O(k) over that PID's requests only,
  where k is typically 1–3 for a vLLM worker; the `pidIndex map[uint32]map[string]*RequestState`
  secondary index (US-301) avoids scanning all active requests across all PIDs
- **`CrossLayerCorrelator` nil channel select**: Go select cases on nil channels block
  forever (never fire); before `SetCUDAEventChannel` is called, `cudaEventCh` is nil
  and that case is effectively disabled — no runtime cost, no guard needed
- **FIFO queue vs heap for eviction**: `container/list` (US-206) provides O(1)
  push-back and O(1) front-pop with no index tracking. This beats `container/heap`
  here because requests arrive chronologically — a FIFO queue perfectly approximates
  age-ordered eviction without the heap's swap-index bookkeeping requirement
- **`unsafe.Sizeof` for aiEventHeaderSize**: `unsafe.Sizeof(T{})` is a compile-time
  constant expression — zero runtime overhead, guaranteed to track struct changes
- **`goleak` dependency**: add to `go.mod` under test scope only
- **No destructive eBPF reload**: `reconnectRingBuffer` only recreates the Go-side
  `ringbuf.Reader` handle; it never reloads the BPF ELF object. BPF map state
  (`agent_stats`, PID maps) is preserved across Go-side reader failure

---

## Open Questions

- Should `CrossLayerCorrelator` also support Triton inference server events from
  `pkg/aimon/` (future framework)? Suggested: yes, design `AttributeCUDAEvent` generic
  enough for any framework's `EventCorrelator`
- Should the Grafana dashboard be auto-provisioned via `monitoring/grafana/` volume
  mount, or manually imported? Current infrastructure uses volume mount — follow that
  pattern
[/PRD]
