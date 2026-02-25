# Ralph Progress Log

This file tracks progress across iterations. Agents update this file
after each iteration and it's included in prompts for context.

## Codebase Patterns (Study These First)

- **BPF struct ↔ Go struct size verification**: The C header `gpu-ebpf/headers/ai_framework_common.bpf.h` uses `__attribute__((packed))` structs. The Go `EventHeader` in `pkg/aimon/vllm/vllm_marker_monitor.go` mirrors the C layout. Use `unsafe.Sizeof(GoStruct{})` for compile-time constants and `gpu-ebpf/utils/check_sizes.c` (via `make check-sizes`) to cross-verify C sizes.
- **Build tag gating**: All files in `pkg/aimon/vllm/` require `//go:build linux` because they depend on eBPF libraries (cilium/ebpf). Tests must also have this tag. Use `GOOS=linux go vet` / `go test -c` to cross-compile from macOS.
- **ringBufReader interface for testability**: `ringBufReader` (in `vllm_marker_monitor.go`) abstracts `ringbuf.Reader` to `Read()/Close()`. The mock (`mockRingBufReader` in `stop_test.go`) blocks on Read until Close, matching real ringbuf behavior. Use this pattern to test goroutine lifecycle without real BPF objects.
- **parseEvent pattern**: `VLLMMarkerMonitor.parseEvent()` deserializes ring buffer bytes using `encoding/binary.LittleEndian` with manual offset math. Header is always `aiEventHeaderSize` bytes, payload follows immediately after.
- **Channel ownership for restart**: `stopCh` creation belongs exclusively in `Start()`, not in the constructor or `Stop()`. The constructor initializes only stable state; `Start()` creates ephemeral channels; `Stop()` closes and nils them. This prevents closed-channel panics on restart.
- **Dual constant sets for event types**: The `common` package defines `EventType` constants (e.g., `EventRequestArrive`) used in `ProcessEvent()`, while the `vllm` package has local `AIEvent*` constants (untyped ints) used in `parseEvent()`. Both must mirror the C `#define` values exactly. The `eventtype_test.go` cross-check section catches drift between them.
- **Registry locking convention**: `MonitorRegistry` uses `sync.RWMutex` — write lock for `Register`/`Unregister`, read lock for `Get`/`GetAll`/`StartAll`/`StopAll`. `GetAll()` always returns a shallow copy so callers never hold a reference to the internal map. Other registries in `pkg/gpumon/` (monitorHandles, BpftimeReader, SharedMemorySubscriber, etc.) already follow this pattern.
- **Per-PID uprobe link management**: `VLLMMarkerMonitor.links` is `map[int][]link.Link` keyed by PID. `AttachProbes(pid)` collects links in a local slice then assigns `m.links[pid] = pidLinks`. `DetachProbes(pid)` closes and deletes only `m.links[pid]`. `Stop()` iterates all PIDs, closes all links, then resets to `make(map[int][]link.Link)`. This prevents detaching one exited worker from destroying monitoring for all other PIDs.
- **pidIndex secondary index pattern**: `EventCorrelator.pidIndex` is `map[uint32]map[string]*RequestState` for O(1) PID→request lookup. Inner key is `"high:low"` via `pidIndexKey()`. Must be maintained in lock-step with the `requests` map at every insertion point (handleRequestArrive, handlePrefillStart implicit creation) and every deletion point (handleRequestComplete, CleanupStale, evictOldest). When the inner map becomes empty, delete the outer PID key to reclaim memory.
- **Import cycle avoidance via bridge types**: `pkg/aimon/common` cannot import `pkg/gpumon` because `gpumon → aimon/vllm → common` creates a cycle. Define bridge types (e.g., `CUDACrossLayerEvent`, `CUDAEventType`) in `common` that mirror the fields needed from `gpumon`. The wiring code (in a higher-level package) converts `gpumon.CUDATraceEvent` to the bridge type before sending on channels. `commonmon` has no such cycle and can be imported directly from `common`.
- **CrossLayerCorrelator lock upgrade pattern**: `attributeCUDA`/`attributeNet` call `LookupActiveRequestForPID` (acquires/releases RLock) to get a `*RequestState` pointer, then take the correlator's write lock (`c.correlator.mu.Lock()`) to modify `state.CUDA`/`state.Network`. The pointer remains valid between locks because Go GC keeps it alive even if the map entry is concurrently evicted. Both files in the `common` package have access to the unexported `mu` field.
- **BPF-side stats via agent_stats array map**: `agent_stats` (BPF_MAP_TYPE_ARRAY, 4 entries) tracks kernel-side event counters. `submit_event()` in `vllm_marker_uprobe.bpf.c` wraps `bpf_ringbuf_output` and atomically increments key=0 (submitted) or key=1 (dropped/ring-full) via `__sync_fetch_and_add`. Go reads via `readBPFDropCounter()` using `ebpf.Map.Lookup(uint32(1), &value)`. Always nil-check both `m.collection` and the map before `Lookup` — nil `*ebpf.Map` panics. Delta tracking in `periodicCleanup()` compares current vs last snapshot since BPF counters are monotonically increasing.
- **Ring buffer error classification and reconnect**: `readEvents()` classifies errors as transient (`io.EOF` or repeated within 1s) vs non-transient. Transient errors enter a configurable backoff sequence (`readBackoffs` field, default 50ms/500ms/5s). After `maxReconnectAttempts` (default 3) consecutive transient failures, `reconnectRingBuffer()` recreates the reader from the existing BPF map *without* reloading the eBPF ELF — preserving all stateful maps (drop counters, PID tracking). The `ringBufFactory` function field abstracts `ringbuf.NewReader` for testability, following the same pattern as the `ringBufReader` interface. Stop() uses RLock when closing ringBuf to coordinate with reconnect's write lock.

---

## 2026-02-25 - US-201
- What was implemented:
  - Created `gpu-ebpf/utils/check_sizes.c` that prints `sizeof(ai_event_header)` and `offsetof(ai_framework_event, ...)` using the actual C header
  - Added `check-sizes` target to `gpu-ebpf/Makefile`
  - Replaced hardcoded `payloadOffset := 24` in `vllm_marker_monitor.go` with `const aiEventHeaderSize = int(unsafe.Sizeof(EventHeader{}))` — a compile-time verified constant
  - Created `pkg/aimon/vllm/parse_test.go` with `TestParseEventRequestArrive`, `TestParseEventAllTypes` (covers ScheduleEnd, PrefillEnd, DecodeEnd, KVCacheAlloc), `TestAIEventHeaderSizeMatchesC`, and `TestParseEventTooShort`
  - Fixed incorrect `_Static_assert` in `ai_framework_common.bpf.h` (claimed 32 bytes, actual packed size is 24)
- Files changed:
  - `gpu-ebpf/utils/check_sizes.c` (new)
  - `gpu-ebpf/Makefile` (added check-sizes target)
  - `gpu-ebpf/headers/ai_framework_common.bpf.h` (fixed comment and _Static_assert: 32→24)
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (added aiEventHeaderSize const, replaced hardcoded 24)
  - `pkg/aimon/vllm/parse_test.go` (new)
- **Learnings:**
  - The C header had `_Static_assert(sizeof(struct ai_event_header) == 32, ...)` but the packed struct is actually 24 bytes. The assert was guarded by `#ifdef __linux__` so it never triggered on macOS dev. Always run `make check-sizes` after modifying BPF headers.
  - Go struct layout for `EventHeader` happens to match the packed C layout at 24 bytes because all fields align naturally (uint64 at 0, uint32 at 8/12, uint8s at 16-19, uint32 at 20). This is coincidental — if fields were reordered, Go padding could diverge from C packed layout.
  - `unsafe.Sizeof` is a compile-time constant expression in Go — zero runtime cost, safe to use in `const` declarations.
---

## 2026-02-25 - US-203
- What was implemented:
  - Replaced `doneCh chan struct{}` with `wg sync.WaitGroup` in `VLLMMarkerMonitor` for tracking all 3 background goroutines (readEvents, processEvents, periodicProcessDiscovery)
  - Each goroutine now calls `defer m.wg.Done()` as its first deferred statement
  - `Start()` calls `m.wg.Add(3)` before launching goroutines
  - `Stop()` rewritten: signals stopCh, closes ringBuf to unblock readEvents, then waits for wg.Wait() with 5s timeout before cleaning up eBPF resources (links, collection)
  - Introduced `ringBufReader` interface (Read/Close) to abstract `ringbuf.Reader` for testability
  - Added `go.uber.org/goleak` test dependency
  - Created `stop_test.go` with `TestVLLMMarkerMonitorStop_NoLeaks` (goleak + mock ring buffer) and `TestVLLMMarkerMonitorStop_Idempotent`
- Files changed:
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (struct field doneCh→wg, ringBufReader interface, Start/Stop/readEvents/processEvents/periodicProcessDiscovery changes)
  - `pkg/aimon/vllm/stop_test.go` (new)
  - `go.mod` / `go.sum` (added go.uber.org/goleak)
- **Learnings:**
  - `ringbuf.Reader.Read()` blocks until data arrives or `Close()` is called. In `Stop()`, closing the ring buffer *before* waiting on the WaitGroup is essential — otherwise `readEvents` never unblocks and the wait times out.
  - The old `doneCh` pattern only tracked one goroutine (readEvents). The other two (processEvents, periodicProcessDiscovery) had no shutdown coordination, meaning Stop() could return while they were still accessing shared state.
  - `ringbuf.Reader` satisfies `ringBufReader` interface implicitly — no adapter needed. The interface is just `Read() (ringbuf.Record, error)` + `Close() error`.
  - For goleak tests that bypass `Start()`, the mock periodicProcessDiscovery goroutine just blocks on `<-m.stopCh` instead of scanning `/proc`. This avoids flaky test failures from filesystem access.
---

## 2026-02-25 - US-204
- What was implemented:
  - Moved `stopCh` creation from `NewVLLMMarkerMonitor()` constructor to `Start()`, so each Start creates a fresh channel
  - `Stop()` now resets all state after goroutine cleanup: `m.stopCh = nil`, `m.ringBuf = nil`, `m.collection = nil`, `m.links = nil`, `m.attachedPIDs = make(...)`, `m.initialized = false`
  - `Start()` recreates `m.stopCh = make(chan struct{})` alongside setting `m.running = true` (under the same lock)
  - Updated existing tests (`TestVLLMMarkerMonitorStop_NoLeaks`, `TestVLLMMarkerMonitorStop_Idempotent`) to manually create `stopCh` since constructor no longer does it
  - Added `TestVLLMMarkerMonitorRestartSafe`: exercises full Start→Stop→Start cycle, verifies state reset after Stop, verifies second Start re-initializes (calls Initialize), verifies no panic from closed channel
- Files changed:
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (Stop state reset, Start channel recreation, constructor stopCh removal)
  - `pkg/aimon/vllm/stop_test.go` (existing test fixes, new TestVLLMMarkerMonitorRestartSafe)
- **Learnings:**
  - Closing a nil channel panics in Go, but reading from a nil channel blocks forever. After Stop() nils out stopCh, a subsequent Start() must recreate it before any goroutine references it.
  - `sync.WaitGroup` resets to zero-value automatically after all Done() calls match Add() calls. No explicit reset needed for restart — the next Start() can call Add(3) on the same wg.
  - `ebpf.Collection{}` (empty struct) is safe to Close() — it ranges over nil maps which is a no-op. Useful for test mocks that bypass real BPF loading.
  - When moving channel creation out of a constructor, all tests that manually wire goroutines (bypassing Start) must be updated to create the channel themselves.
---

## 2026-02-25 - US-205
- What was implemented:
  - Audited all 27 AI_EVENT_* defines in `ai_framework_common.bpf.h` against Go constants in both `pkg/aimon/common/monitor_interface.go` and `pkg/aimon/vllm/vllm_marker_monitor.go`
  - Added 4 missing constants to `common/monitor_interface.go`: `EventAttentionStart=28`, `EventAttentionEnd=29`, `EventDraftStart=45`, `EventDraftEnd=46`
  - Added 5 missing constants to `vllm/vllm_marker_monitor.go`: `AIEventRequestError=4`, `AIEventBatchStart=10`, `AIEventBatchEnd=11`, `AIEventInferenceStart=20`, `AIEventInferenceEnd=21`
  - Added `default: atomic.AddUint64(&m.parseErrors, 1)` branch to both `parseEvent()` and `ProcessEvent()` so unknown event types are counted, not silently ignored
  - Created `pkg/aimon/vllm/eventtype_test.go` with `TestEventTypeValues` (3 test sections: local constants, common constants, cross-check between them — 78 subtests total) and `TestParseEventUnknownTypeIncrementsParseErrors`
- Files changed:
  - `pkg/aimon/common/monitor_interface.go` (added 4 missing EventType constants)
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (added 5 missing AIEvent constants, added default branches in parseEvent and ProcessEvent)
  - `pkg/aimon/vllm/eventtype_test.go` (new)
- **Learnings:**
  - The `common` and `vllm` packages maintained separate constant sets that had drifted apart. The `vllm` local constants had Attention/Draft types that `common` lacked, while `vllm` was missing RequestError, Batch*, and Inference* types. The C header was the source of truth for both.
  - The `parseErrors` field already existed on `VLLMMarkerMonitor` (added in a prior iteration) but was never incremented — this was the perfect place to wire up the default branch.
  - `sync/atomic.AddUint64` works directly on struct fields accessed by `&m.parseErrors` — no need for a separate atomic wrapper type.
---

## 2026-02-25 - US-206
- What was implemented:
  - Replaced O(n) `evictOldest` (full map scan) with O(1) FIFO `container/list`-based arrival queue in `EventCorrelator`
  - Added `arrivalQueue *list.List` to `EventCorrelator` and `queueElem *list.Element` to `RequestState`
  - `handleRequestArrive` pushes to back of queue; `handleRequestComplete` and `CleanupStale` remove from queue before deleting from map
  - `evictOldest` pops front of queue with lazy deletion: already-completed entries are silently skipped
  - Added `lastEvictedCount uint64` field; `GetStatistics()` now returns 5 values (added `evicted`)
  - `handlePrefillStart` implicit request creation also pushes to FIFO queue (prevents orphaned requests)
  - Added `periodicCleanup(ctx)` goroutine to `VLLMMarkerMonitor` that calls `m.correlator.CleanupStale()` every `m.cleanupInterval`
  - Added `cleanupInterval time.Duration` field to `VLLMMarkerMonitor` (default 60s) and `CleanupInterval` to `VLLMMarkerMonitorConfig`
  - Wired `periodicCleanup` into `Start()` as the 4th goroutine (`wg.Add(4)`)
  - Updated existing stop tests (`wg.Add(3)` → `wg.Add(4)` with 4th mock goroutine)
  - Created `pkg/aimon/common/event_correlator_test.go` with:
    - `TestCleanupStale_RemovesOldRequests` (10 backdated requests, all removed)
    - `TestEvictOldest_NoLeakOnCompletion` (completed request removed from queue, evictOldest is no-op)
    - `TestEvictOldest_FIFOOrder` (verifies FIFO eviction order)
    - `TestEvictOldest_LazyDeletion` (completed requests lazily skipped during eviction)
    - `TestGetStatistics_ReturnsEvictedCount` (5th return value)
    - `BenchmarkEvictOldest` (7.185 ns/op, 0 allocs — well under <1ms)
- Files changed:
  - `pkg/aimon/common/event_correlator.go` (FIFO queue, lastEvictedCount, GetStatistics 5th return, queue management in handleRequestArrive/Complete/PrefillStart/CleanupStale)
  - `pkg/aimon/common/event_correlator_test.go` (new)
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (cleanupInterval field, VLLMMarkerMonitorConfig.CleanupInterval, periodicCleanup goroutine, wg.Add(4))
  - `pkg/aimon/vllm/stop_test.go` (updated wg.Add(3)→wg.Add(4) with 4th mock goroutine in all 3 tests)
- **Learnings:**
  - `container/list` provides O(1) PushBack, Front, Remove — ideal for FIFO queues. The `*list.Element` stored on `RequestState` enables O(1) removal when a request completes normally, preventing queue growth on the happy path.
  - Lazy deletion in `evictOldest` eliminates the need for any index/bookkeeping: pop front, check if key still exists in map, skip if not. This handles the race where a request completes between being queued and being evicted.
  - The `handlePrefillStart` implicit request creation path also needed FIFO queue integration — without it, requests that skip the Arrive event would be orphaned in the map but invisible to eviction.
  - `GetStatistics()` return value change was safe because no Go code called `correlator.GetStatistics()` — only documentation references existed. The VLLMMarkerMonitor's own `GetStatistics()` is a different method signature.
  - `container/list` elements store `interface{}` values, requiring a type assertion (`front.Value.(requestKey)`) on retrieval. This is safe because only `handleRequestArrive` and `handlePrefillStart` push values, and they always push `requestKey`.
---

## 2026-02-25 - US-207
- What was implemented:
  - Audited all global/shared monitor registries across `pkg/aimon/` (9 structs) and `pkg/gpumon/` for map reads/writes without locks
  - Found only `MonitorRegistry` in `pkg/aimon/common/monitor_interface.go` lacked thread safety — all other registries (EventCorrelator, monitorHandles, BpftimeReader, SharedMemorySubscriber, GPUEBPFMonitor, NVMLMonitor, CUDAUprobeMonitor, VLLMMarkerMonitor) already had proper `sync.RWMutex` protection
  - Added `sync.RWMutex` field `mu` to `MonitorRegistry` struct
  - `Register()` and new `Unregister()` use write lock (`mu.Lock`)
  - `Get()` uses read lock (`mu.RLock`)
  - `GetAll()` uses read lock and returns a shallow copy of the map (not a reference)
  - `StartAll()` and `StopAll()` use read lock for iteration
  - Added comprehensive locking convention comment above the `MonitorRegistry` struct
  - Created `pkg/aimon/common/monitor_registry_test.go` with:
    - `TestMonitorRegistry_RegisterAndGet` (basic CRUD verification)
    - `TestMonitorRegistry_Unregister` (removal verification)
    - `TestMonitorRegistry_GetAllReturnsCopy` (mutation isolation proof)
    - `TestMonitorRegistry_ConcurrentAccess` (10 goroutines × 200 iterations: register, get, getall, unregister — designed for `go test -race`)
- Files changed:
  - `pkg/aimon/common/monitor_interface.go` (added `sync` import, `sync.RWMutex` field, locking in all methods, `Unregister()` method, locking convention comment)
  - `pkg/aimon/common/monitor_registry_test.go` (new)
- **Learnings:**
  - The `common` package has no eBPF dependencies, so test files don't need `//go:build linux` tags (unlike `pkg/aimon/vllm/` tests).
  - All 8 other registry/shared-map structures in the codebase already had proper locking — only the high-level `MonitorRegistry` was missed, likely because it was initially used single-threaded during startup.
  - `GetAll()` returning a direct map reference is a subtle but critical concurrency bug: even with internal locking, callers iterating the returned map race with concurrent `Register`/`Unregister` calls that mutate the same map.
---

## 2026-02-25 - US-202
- What was implemented:
  - Changed `VLLMMarkerMonitor.links` from `[]link.Link` to `map[int][]link.Link` for per-PID uprobe link tracking
  - Initialized `links` as `make(map[int][]link.Link)` in `NewVLLMMarkerMonitor` constructor
  - In `AttachProbes(pid)`: collect successfully attached links in a local `pidLinks []link.Link`, assign `m.links[pid] = pidLinks`; log message now reports `len(pidLinks)` instead of total link count
  - In `DetachProbes(pid)`: close and delete only `m.links[pid]`; links for other PIDs remain untouched
  - In `Stop()`: iterate `for _, pidLinks := range m.links` to close all remaining links; reset `m.links = make(map[int][]link.Link)` after cleanup
  - Created `pkg/aimon/vllm/detach_test.go` with `TestDetachProbes_DoesNotAffectOtherPIDs` and `TestStop_ClosesAllPIDLinks`
- Files changed:
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (struct field, constructor, AttachProbes, DetachProbes, Stop)
  - `pkg/aimon/vllm/detach_test.go` (new)
- **Learnings:**
  - `link.Link` from `cilium/ebpf` has an unexported `isLink()` method, preventing direct mock implementations from outside the `link` package. For unit tests, use empty `[]link.Link{}` slices (no Close calls triggered) or `make([]link.Link, N)` with nil entries for PIDs that won't be iterated by the code under test.
  - When changing `links` from a flat slice to a per-PID map, `Stop()` must reset to `make(map[int][]link.Link)` (not `nil`) to match the constructor's initialization pattern and keep the struct restart-safe per US-204.
  - The old `DetachProbes` had a critical bug: `m.links = nil` closed ALL uprobe links across ALL PIDs when detaching from a single PID. In a multi-worker vLLM deployment, detaching from one exited worker would silently destroy monitoring for all other running workers.
---

## 2026-02-25 - US-301
- What was implemented:
  - Added `TimeWindow` struct with `ContainsNs(tsNs uint64) bool` method that checks closed windows (EndNs must be > 0)
  - Added `CUDAPhaseStats` struct with 6 uint64 fields for prefill/decode memory allocation, kernel count, and kernel nanoseconds
  - Added `NetworkStats` struct with SrcAddr, DstAddr strings and BytesReceived, BytesSent uint64 and RTTUs, Retransmits uint32
  - Extended `RequestState` with `PrefillWindow TimeWindow`, `DecodeWindows []TimeWindow`, `CUDA CUDAPhaseStats`, `Network NetworkStats`, `currentPhase string`
  - Updated `handlePrefillStart` to set `currentPhase="prefill"` and `PrefillWindow.StartNs`
  - Updated `handlePrefillEnd` to set `currentPhase=""` and `PrefillWindow.EndNs`
  - Updated `handleDecodeStart` to set `currentPhase="decode"` and append new `TimeWindow` to `DecodeWindows`
  - Updated `handleDecodeEnd` to set `currentPhase=""` and close the last decode window (with bounds-check)
  - Added `pidIndex map[uint32]map[string]*RequestState` secondary index to `EventCorrelator`, initialized in `NewEventCorrelator()`
  - Maintained `pidIndex` in lock-step at all 5 mutation points: `handleRequestArrive` (add), `handlePrefillStart` implicit creation (add), `handleRequestComplete` (delete), `CleanupStale` (delete), `evictOldest` (delete)
  - When inner map becomes empty after deletion, outer PID key is deleted to prevent memory leaks
  - Added `LookupActiveRequestForPID(pid uint32, tsNs uint64) *RequestState` — uses `pidIndex` for O(1) PID lookup then scans only that PID's requests for phase window match; falls back to most-recently-arrived
  - Added `pidIndexKey(high, low uint64) string` helper using `fmt.Sprintf`
  - Created 5 new test functions: `TestTimeWindow_ContainsNs` (7 subtests), `TestRequestState_PhaseWindows`, `TestLookupActiveRequestForPID_HitsCorrectWindow`, `TestPIDIndex_CleanedUpOnCompletion`, `TestPIDIndex_CleanedUpByCleanupStale`
- Files changed:
  - `pkg/aimon/common/event_correlator.go` (new structs, RequestState fields, handler updates, pidIndex, LookupActiveRequestForPID)
  - `pkg/aimon/common/event_correlator_test.go` (5 new test functions appended)
- **Learnings:**
  - The `pidIndex` must be maintained at 5 separate mutation points — 2 insertions (handleRequestArrive, handlePrefillStart implicit path) and 3 deletions (handleRequestComplete, CleanupStale, evictOldest). Missing any single point causes a memory leak or stale reference. The evictOldest path is easy to forget since it's called internally from handleRequestArrive.
  - `currentPhase` is unexported (lowercase) because it's internal state used by the correlator for CUDA attribution in upcoming US-302/303, not part of the public API. Tests in the same package can still access it directly.
  - `TimeWindow.ContainsNs` with `EndNs == 0` returning false is important: an open (in-progress) phase window should not match CUDA events because we don't yet know the full extent. Callers like `LookupActiveRequestForPID` fall back to the most-recently-arrived request when no closed window matches.
  - DecodeWindows grows by append; each decode iteration creates a new window. The bounds-check `len(state.DecodeWindows) > 0` in handleDecodeEnd prevents index-out-of-range if a stale DecodeEnd arrives without a matching DecodeStart.
---

## 2026-02-25 - US-302
- What was implemented:
  - Created `pkg/aimon/common/cross_layer_correlator.go` with `//go:build linux` tag — standalone orchestrator decoupled from any framework monitor
  - `CrossLayerCorrelator` struct with: `correlator *EventCorrelator`, three event channels (`vllmEventCh`, `cudaEventCh`, `netEventCh`), `metrics *CrossLayerMetrics`, `stopCh chan struct{}`, `wg sync.WaitGroup`, atomic counters `cudaAttributed/cudaMissed/netAttributed/netMissed uint64`
  - `CUDACrossLayerEvent` and `CUDAEventType` bridge types to avoid import cycle (`common → gpumon → vllm → common`). Constants: `CUDAEventMalloc=1`, `CUDAEventMallocAsync=3`, `CUDAEventKernelLaunch=20`
  - `CrossLayerMetrics` struct with 3 Prometheus histogram vectors: CUDA memory, CUDA kernels, network bytes per request
  - `NewCrossLayerCorrelator(correlator, metrics)` constructor; `Set{VLLM,CUDA,Network}EventChannel()` setters
  - `Start(ctx)` creates stopCh, launches single `run()` goroutine with `wg.Add(1)`/`defer wg.Done()`
  - `Stop()` closes stopCh, waits `wg.Wait()` with 5s timeout, nils stopCh (idempotent)
  - `run()` select loop handles all 3 event channels + `ctx.Done()` + `stopCh`; nil channels never selected
  - `attributeCUDA()`: calls `LookupActiveRequestForPID`, takes write lock, discriminates Malloc/MallocAsync vs KernelLaunch, updates `state.CUDA.{Prefill,Decode}MemAllocBytes` or `{Prefill,Decode}KernelCount` based on `state.currentPhase`
  - `attributeNet()`: same lookup pattern, fills `state.Network.BytesSent/BytesReceived/RTTUs` based on TCP event type
  - `handleVLLMEvent()`: forwards to `correlator.ProcessEvent()`, emits cross-layer histograms on `EventRequestComplete`
  - `GetStatistics()` returns `(cudaHit, cudaMiss, netHit, netMiss uint64)` via atomic loads
  - Created `pkg/aimon/common/cross_layer_correlator_test.go` with 8 tests: `TestAttributeCUDA_Hit`, `TestAttributeCUDA_Miss`, `TestAttributeNet_Hit`, `TestAttributeNet_Miss`, `TestCrossLayerCorrelator_StartStop` (goleak), `TestCrossLayerCorrelator_StartStop_ContextCancel`, `TestCrossLayerCorrelator_ChannelClose`, `TestCrossLayerCorrelator_EventFlow` (end-to-end through channels)
- Files changed:
  - `pkg/aimon/common/cross_layer_correlator.go` (new)
  - `pkg/aimon/common/cross_layer_correlator_test.go` (new)
- **Learnings:**
  - `pkg/gpumon/vllm_marker_monitor_wrapper.go` imports `pkg/aimon/vllm`, creating the dependency chain `gpumon → vllm → common`. Any import of `gpumon` from `common` creates a cycle. The solution is bridge types (`CUDACrossLayerEvent`) that mirror only the fields needed for cross-layer correlation. This is architecturally sound — the common package stays dependency-free from gpumon.
  - `pkg/commonmon` has no dependency on `aimon/common` or `gpumon`, so it can be imported from `common` without cycles. Only `gpumon` has the cycle issue.
  - The lock upgrade pattern (RLock in Lookup → Write Lock for modification) works because `*RequestState` pointers remain valid in Go even after map eviction — the GC keeps the struct alive as long as any reference exists. The TOCTOU window between locks is benign: worst case we modify an already-evicted request (no-op from the system's perspective).
  - `commonmon.EventTypeTCPSendMsg` (`0x10`) and `EventTypeTCPRecvMsg` (`0x11`) are untyped constants, compatible with `uint8` for switch comparison against `EventHeader.EventType`.
  - The `//go:build linux` tag is necessary because importing `commonmon` pulls in files with CGO (`#include <bpf/bpf.h>`) that fail on macOS. The tag excludes the file from macOS compilation while `GOOS=linux go vet` validates it from macOS.
---

## 2026-02-25 - US-401
- What was implemented:
  - Replaced the simple `continue` after non-ErrClosed errors in `readEvents()` with error classification: `io.EOF` or repeated errors within 1 second are classified as transient and enter a backoff sequence (50ms, 500ms, 5s by default)
  - After `maxReconnectAttempts` (default 3) consecutive transient failures, `reconnectRingBuffer()` is called
  - Implemented `reconnectRingBuffer(ctx context.Context, cooldown time.Duration) bool`: closes and nils `m.ringBuf` under write lock, attempts `ringbuf.NewReader` via `ringBufFactory` as the only recovery path — does NOT fall back to full eBPF ELF reload
  - If `ringbuf.NewReader` fails (BPF map gone): returns false, readEvents exits cleanly
  - Added `ringbufReconnects uint64` atomic counter to track successful reconnections
  - Added `maxReconnectAttempts int` configurable field (default: 3) to both struct and `VLLMMarkerMonitorConfig`
  - Added `ringBufFactory func(*ebpf.Map) (ringBufReader, error)` for testability — defaults to `ringbuf.NewReader` in constructor, overridden in tests
  - Added `readBackoffs []time.Duration` field for test-configurable backoff durations
  - Updated `Stop()` to use `RLock` when closing ringBuf to coordinate with `reconnectRingBuffer`'s write lock — prevents nil-pointer race
  - Created `pkg/aimon/vllm/reconnect_test.go` with 3 tests:
    - `TestReadEvents_Reconnects`: injects reader returning io.EOF 3 times, verifies reconnect fires and events flow again (ringbufReconnects == 1)
    - `TestReadEvents_ReconnectFails`: nil collection → reconnect fails → readEvents exits cleanly
    - `TestReadEvents_NonTransientErrorNoReconnect`: single non-io.EOF error does not trigger reconnect
- Files changed:
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (imports, struct fields, config, constructor, readEvents rewrite, reconnectRingBuffer new method, Stop lock fix)
  - `pkg/aimon/vllm/reconnect_test.go` (new)
- **Learnings:**
  - The `ringBufFactory` function field pattern mirrors the `ringBufReader` interface pattern — both abstract away real BPF resources for testability. The factory handles creation, the interface handles usage.
  - `reconnectRingBuffer` must hold the write lock for the entire close-and-replace cycle to prevent `Stop()` from observing a nil `m.ringBuf` between the close and the new reader assignment. Stop() uses RLock when reading `m.ringBuf` to coordinate.
  - For tests, `readBackoffs` must be very short (1-3ms) to avoid 5+ second test durations. Making backoffs a struct field rather than hardcoded constants enables this without adding config surface area.
  - `ebpf.Collection` with `Maps: map[string]*ebpf.Map{"vllm_marker_events": nil}` is sufficient for test mocks — the `ringBufFactory` ignores the `*ebpf.Map` argument in tests, so the nil value works fine. The key just needs to exist in the map for the nil-check to pass.
  - The error classification distinguishes between io.EOF (always transient) and other errors (transient only if repeated within 1 second). First occurrence of a non-io.EOF error just logs and continues, starting the 1-second window for repeat detection.
---

## 2026-02-26 - US-402
- What was implemented:
  - Added `agent_stats` BPF array map (BPF_MAP_TYPE_ARRAY, max_entries=4, key __u32, value __u64) to `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c`: key=0 tracks events submitted, key=1 tracks events dropped (ring full)
  - Created `submit_event()` inline helper that wraps `bpf_ringbuf_output` — on success increments agent_stats[0] via `__sync_fetch_and_add`, on failure (return < 0) increments agent_stats[1]
  - Replaced all 17 direct `bpf_ringbuf_output` calls across all uprobe handlers with `submit_event(event)` for uniform drop tracking
  - Added `readBPFDropCounter() uint64` method to `VLLMMarkerMonitor` that reads agent_stats[1] via `ebpf.Map.Lookup`; returns 0 gracefully if collection is nil, map doesn't exist, or lookup fails
  - Added `lastBPFDropCount` and `bpfDropsTotal` uint64 fields to `VLLMMarkerMonitor` for delta tracking
  - Extended `periodicCleanup()` to read BPF drop counter each tick, compute delta from last snapshot, and accumulate to `bpfDropsTotal` with log output
  - Created `pkg/aimon/vllm/bpf_drop_counter_test.go` with `TestReadBPFDropCounter_ReturnsZero` (3 subtests: nil collection, missing map, nil map entry) and `TestPeriodicCleanup_ReadsBPFDropCounter`
- Files changed:
  - `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c` (agent_stats map, submit_event helper, all 17 call sites)
  - `pkg/aimon/vllm/vllm_marker_monitor.go` (struct fields, readBPFDropCounter method, periodicCleanup delta logic)
  - `pkg/aimon/vllm/bpf_drop_counter_test.go` (new)
- **Learnings:**
  - The existing BPF code uses `bpf_ringbuf_output` (copy-based) rather than `bpf_ringbuf_reserve`/`bpf_ringbuf_submit` (zero-copy). Drop detection works equally well with both: `bpf_ringbuf_output` returns negative on ring-full, while `bpf_ringbuf_reserve` returns NULL. The `submit_event()` wrapper checks the return value and routes to the appropriate stats counter.
  - BPF array maps (BPF_MAP_TYPE_ARRAY) are zero-initialized by the kernel, so a freshly loaded agent_stats map starts all counters at 0 — no explicit initialization needed in BPF code.
  - `__sync_fetch_and_add` is the correct BPF atomic operation for concurrent counter increments from per-CPU uprobe handlers. It generates `lock xadd` on x86 — safe for multiple CPUs hitting the same array slot.
  - The `readBPFDropCounter()` method uses `m.mu.RLock` to safely read `m.collection` since `reconnectRingBuffer` and `Stop()` modify it under the write lock. The pattern mirrors how `Stop()` reads `m.ringBuf`.
  - `ebpf.Map.Lookup` with a nil `*ebpf.Map` pointer panics, so the nil-check before calling Lookup is mandatory (not just defensive).
  - Delta tracking (`lastBPFDropCount` snapshot) is necessary because the BPF counter is monotonically increasing — `selfMetrics` (US-403) will need incremental deltas, not absolute values.
---

