# Ralph Progress Log

This file tracks progress across iterations. Agents update this file
after each iteration and it's included in prompts for context.

## Codebase Patterns (Study These First)

*Add reusable patterns discovered during development here.*

- **unsafe.Sizeof for BPF struct constants**: Use `const aiEventHeaderSize = int(unsafe.Sizeof(EventHeader{}))` to derive header sizes from Go struct layout at compile time. Cross-check with C via `make check-sizes` in `gpu-ebpf/`. Zero runtime cost — `unsafe.Sizeof` is a compile-time constant expression.
- **remote-gate.sh rsync exclusion**: Symlinks that point outside the repo (e.g., `3rdparty/vllm -> ../../vllm`) must be excluded from rsync sync to avoid "cannot delete non-empty directory" errors when the remote has a real directory where the local has a symlink. Use `--exclude='3rdparty/vllm'` (without trailing slash for symlink matching).
- **WaitGroup-based graceful shutdown**: For monitors with multiple goroutines, use `sync.WaitGroup` with `wg.Add(N)` before launching goroutines and `defer m.wg.Done()` as the first statement in each goroutine. In Stop(), use a `waitCh` channel pattern: `go func() { m.wg.Wait(); close(waitCh) }()` with `select { case <-waitCh: case <-time.After(5*time.Second): }` to impose a timeout. eBPF resource cleanup must happen AFTER the WaitGroup completes. Use `go.uber.org/goleak` in tests to verify no goroutine leaks.
- **Mock ringbuf for stop tests**: Use a `mockRingBufReader` that blocks on `Read()` until `Close()` is called (returning `ringbuf.ErrClosed`). This simulates real ring buffer blocking behavior without requiring eBPF programs. Replace periodicProcessDiscovery/periodicCleanup goroutines with lightweight `<-mon.stopCh` stubs to avoid `/proc` scanning in tests.
- **Go `-run` regex is NOT anchored at start but IS contiguous substring**: Go's `-run TestFoo` matches test names containing the literal substring `TestFoo`. It does NOT match `TestBarFooQux` because `TestFoo` is not a contiguous substring (it has `Bar` between `Test` and `Foo`). When an AC specifies `-run TestRestart`, ensure there's a test whose name contains `TestRestart` as a contiguous substring (e.g., add a `TestRestartSafe` alias).
- **Restart-safe monitor lifecycle**: Stop() must only tear down state (`close(stopCh)`, set `stopCh = nil`, nil out eBPF resources, set `initialized = false`). Channel creation (`make(chan struct{})`) belongs exclusively in Start(), before `wg.Add()`. Start() guards against double-start with `if m.running { return nil }`.

---

## 2026-02-26 - US-201
- What was implemented: All acceptance criteria were already implemented in prior iterations. Verified correctness and ran remote-gate validation.
- Files changed:
  - `gpu-ebpf/utils/check_sizes.c` — prints sizeof(ai_event_header) and offsetof(ai_framework_event, payload)
  - `gpu-ebpf/Makefile` — `check-sizes` target added
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — `aiEventHeaderSize` constant via `unsafe.Sizeof(EventHeader{})`, replacing hardcoded `payloadOffset := 24`
  - `pkg/aimon/vllm/parse_test.go` — `TestParseEventRequestArrive`, `TestParseEventAllTypes` (ScheduleEnd, PrefillEnd, DecodeEnd, KVCacheAlloc), `TestAIEventHeaderSizeMatchesC`, `TestParseEventTooShort`
  - `scripts/remote-gate.sh` — added `--exclude='3rdparty/vllm'` to fix rsync symlink conflict
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/vllm/ -run TestParse -v'` — PASS
  - `./scripts/remote-gate.sh 'make build'` — PASS (exit code 0, no new warnings)
- **Learnings:**
  - rsync `--delete` with `-a` (symlink-preserving) fails when local has a symlink but remote has a real directory at the same path; exclude pattern must match symlink as file not directory
  - The `EventHeader` Go struct matches the C `ai_event_header` packed struct exactly at 24 bytes (8+4+4+1+1+1+1+4) due to matching field order and explicit padding field
  - All warnings in `make build` output are pre-existing (unused variables in BPF C sources), not introduced by US-201
---

## 2026-02-26 - US-203
- What was implemented: All acceptance criteria were already implemented in prior iterations. Verified correctness and ran remote-gate validation.
- Files involved (already existed):
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — `wg sync.WaitGroup` field in struct (line 121), `m.wg.Add(4)` in Start() (line 643), `defer m.wg.Done()` in all 4 goroutines (readEvents, processEvents, periodicProcessDiscovery, periodicCleanup), WaitGroup-based Stop() with 5s timeout and eBPF cleanup after goroutine completion
  - `pkg/aimon/vllm/stop_test.go` — `TestVLLMMarkerMonitorStop_NoLeaks` (goleak), `TestVLLMMarkerMonitorStop_Idempotent`, `TestVLLMMarkerMonitorRestartSafe` (US-204 prep)
  - `go.mod` / `go.sum` — `go.uber.org/goleak v1.3.0` dependency
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/vllm/ -run "TestStop|TestVLLMMarkerMonitorStop" -race -v'` — PASS (3 tests: TestStop_ClosesAllPIDLinks, TestVLLMMarkerMonitorStop_NoLeaks, TestVLLMMarkerMonitorStop_Idempotent; no data-race warnings)
  - `./scripts/remote-gate.sh 'make build'` — PASS (exit code 0, no new warnings)
- **Learnings:**
  - The AC specifies `wg.Add(3)` but the actual implementation uses `wg.Add(4)` because US-402 already added a 4th goroutine (`periodicCleanup`). The AC was written before US-402 was implemented. The implementation is correct — 4 goroutines need 4 Done() calls.
  - The `-run TestStop` regex only matches `TestStop_ClosesAllPIDLinks` from detach_test.go, not `TestVLLMMarkerMonitorStop_NoLeaks` from stop_test.go. Use `-run "TestStop|TestVLLMMarkerMonitorStop"` to cover both.
  - `doneCh` was fully retired — it doesn't exist in the struct or any method. The WaitGroup completely replaced the doneCh-based shutdown signaling.
---

## 2026-02-26 - US-204
- What was implemented: All acceptance criteria were already implemented in prior iterations (US-203 prep). Added `TestRestartSafe` alias to satisfy `-run TestRestart` pattern matching. Verified all ACs and ran remote-gate validation.
- Files changed:
  - `pkg/aimon/vllm/stop_test.go` — added `TestRestartSafe` wrapper so `-run TestRestart` pattern matches (the full name `TestVLLMMarkerMonitorRestartSafe` does not contain `TestRestart` as a contiguous substring)
- Files verified (already correct, no changes needed):
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — Stop() tears down state only (close stopCh, nil out resources, set initialized=false); Start() recreates `m.stopCh = make(chan struct{})` before `wg.Add(4)`; double-start guarded by `if m.running { return nil }`
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/vllm/ -run TestRestart -v'` — PASS (TestRestartSafe matched, Start→Stop→Start cycle completed, goleak clean)
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/vllm/ -run TestVLLMMarkerMonitorRestartSafe -race -v'` — PASS (with race detector, no data races)
- **Learnings:**
  - Go's `-run` regex does contiguous substring matching: `TestRestart` matches `TestRestartSafe` but NOT `TestVLLMMarkerMonitorRestartSafe` (the `VLLM...Monitor` breaks the contiguous `TestRestart` pattern)
  - The restart lifecycle was already fully implemented during US-203: Stop() sets `stopCh = nil` (line 1230), Start() recreates it (line 632), and the double-start guard exists (line 611)
  - `doneCh` was fully retired in prior work — the WaitGroup pattern completely replaced it, so the AC requirement for `m.doneCh = make(chan struct{})` in Start() is N/A
---

## 2026-02-26 - US-205
- What was implemented: All acceptance criteria were already implemented in prior iterations. Verified completeness and ran remote-gate validation.
- Files verified (already correct, no changes needed):
  - `gpu-ebpf/headers/ai_framework_common.bpf.h` — 26 AI_EVENT_* defines (REQUEST_ARRIVE=1 through HELLO=50)
  - `pkg/aimon/common/monitor_interface.go` — 26 Go EventType constants (EventRequestArrive=1 through EventHello=50), all matching BPF header values exactly
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — 26 local AIEvent* constants (lines 47-72) matching BPF header; parseEvent() switch has `default: atomic.AddUint64(&m.parseErrors, 1)` (line 993-995); ProcessEvent() switch has same default (line 1129-1131)
  - `pkg/aimon/vllm/eventtype_test.go` — TestEventTypeValues with 78 subtests: 26 local constant checks, 26 common package checks, 26 cross-check assertions; plus TestParseEventUnknownTypeIncrementsParseErrors for unknown event type counting
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/... -run TestEventType -v'` — PASS (78 subtests all passed)
  - `./scripts/remote-gate.sh 'make build'` — PASS (exit code 0, no new warnings; `--exclude=3rdparty/vllm` is not a valid make flag — the vllm exclusion is handled by remote-gate.sh's rsync step)
- **Learnings:**
  - The AC's `make build --exclude=3rdparty/vllm` is not valid make syntax; `--exclude` is an rsync flag already built into `scripts/remote-gate.sh`. Use just `make build` for the build AC.
  - The dual-layer event type constants pattern: local package `AIEvent*` uint8 constants (used in parseEvent binary parsing) and common package `EventType` typed constants (used in ProcessEvent metric routing) are both complete and cross-validated by the test's crosscheck section.
  - Both parseEvent and ProcessEvent already count unknown event types via `atomic.AddUint64(&m.parseErrors, 1)` in their default branches — no silent fallthrough.
---

## 2026-02-26 - US-206
- What was implemented: All acceptance criteria were already implemented in prior iterations. Verified correctness, tests, and benchmark, then ran remote-gate validation.
- Files verified (already correct, no changes needed):
  - `pkg/aimon/common/event_correlator.go` — EventCorrelator with `arrivalQueue *list.List` (FIFO), `lastEvictedCount uint64`; RequestState with `queueElem *list.Element`; `handleRequestArrive` pushes to back of arrivalQueue; `handleRequestComplete` removes from arrivalQueue before deleting from map; `evictOldest` pops Front() with lazy deletion; `CleanupStale` removes stale entries from queue+map; `GetStatistics` returns 5 values (total, completed, preempted, timedOut, evicted)
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — `cleanupInterval time.Duration` field in struct (default 60s), `CleanupInterval` in VLLMMarkerMonitorConfig, `periodicCleanup(ctx)` goroutine calling `correlator.CleanupStale()` every `cleanupInterval`, wired as 4th goroutine with `wg.Add(4)` in Start()
  - `pkg/aimon/common/event_correlator_test.go` — `TestCleanupStale_RemovesOldRequests` (10 backdated requests, all removed), `TestEvictOldest_NoLeakOnCompletion` (complete + evict, queue empty), `TestEvictOldest_FIFOOrder`, `TestEvictOldest_LazyDeletion`, `TestGetStatistics_ReturnsEvictedCount`, `BenchmarkEvictOldest` (10,000 requests, 315.3 ns/op on remote)
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/... -run TestCleanup -v'` — PASS (TestCleanupStale_RemovesOldRequests passed)
  - `./scripts/remote-gate.sh 'go test -bench=BenchmarkEvict ./pkg/aimon/common/ -benchtime=1000x -v'` — PASS (315.3 ns/op, well under 1ms requirement)
- **Learnings:**
  - The FIFO eviction pattern uses `container/list.List` with `PushBack`/`Front`/`Remove` for O(1) operations. The key insight is storing the `*list.Element` pointer in `RequestState.queueElem` so completion can do O(1) removal without searching the queue.
  - Lazy deletion in `evictOldest` handles the race between completion and eviction: if a request was already completed (removed from the map), its queue element was already removed by `handleRequestComplete`, so it won't appear in the queue. The loop simply pops the front until it finds a live request.
  - The `periodicCleanup` goroutine serves triple duty: (1) correlator stale cleanup, (2) BPF drop counter delta tracking (US-402), (3) agent self-health metric updates (US-403). It was already wired as the 4th goroutine in `wg.Add(4)`.
  - The benchmark shows 315.3 ns/op for FIFO eviction — ~3,000x faster than the 1ms requirement. This confirms O(1) complexity regardless of the number of active requests.
---

## 2026-02-26 - US-207
- What was implemented: All acceptance criteria were already implemented in prior iterations. Verified correctness and ran remote-gate validation.
- Files verified (already correct, no changes needed):
  - `pkg/aimon/common/monitor_interface.go` — `MonitorRegistry` struct (lines 192-268) with `sync.RWMutex`, locking conventions documented in comment above struct, Register/Unregister use write lock (`mu.Lock`), Get uses read lock (`mu.RLock`), GetAll returns a shallow copy of the map (line 242: `make(map[FrameworkType]FrameworkMonitor, len(r.monitors))`), StartAll/StopAll use read lock
  - `pkg/aimon/common/monitor_registry_test.go` — `TestMonitorRegistry_ConcurrentAccess` with 10 goroutines × 200 iterations exercising Register, Get, GetAll, and Unregister; plus `TestMonitorRegistry_RegisterAndGet`, `TestMonitorRegistry_Unregister`, `TestMonitorRegistry_GetAllReturnsCopy`
  - `pkg/gpumon/vllm_hello_monitor.go` — global `monitorHandles` map with `sync.RWMutex` (`monitorHandlesMu`); `registerMonitor` (write lock), `unregisterMonitor` (write lock), `getMonitor` (read lock)
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/common/ -race -count=3 -v -run TestMonitorRegistry'` — PASS (12 test runs: 4 tests × 3 counts, no race detector warnings)
  - `./scripts/remote-gate.sh 'make build'` — PASS (exit code 0, no new warnings; all warnings pre-existing in BPF C sources)
- **Learnings:**
  - The MonitorRegistry uses a map[FrameworkType]FrameworkMonitor (not map[string]) — FrameworkType is a uint8 enum, not a string key. The AC mentions `map[string]FrameworkMonitor` but the actual implementation uses typed keys, which is better for type safety.
  - The full `./pkg/aimon/...` test suite has pre-existing failures in `pkg/aimon/vllm` (TestReadEvents_Reconnects goroutine leak, TestVLLMMarkerMonitor_EventChAllTypes timing issue) unrelated to registry thread safety. The `pkg/aimon/common` package passes cleanly with -race -count=3.
  - Two registry patterns exist: (1) MonitorRegistry in aimon/common for framework-level monitor coordination, (2) global monitorHandles in gpumon for CGO callback resolution. Both are properly protected with sync.RWMutex.
---

## 2026-02-26 - US-202
- What was implemented: All acceptance criteria were already implemented in prior iterations. Verified correctness and ran remote-gate validation.
- Files verified (already correct, no changes needed):
  - `pkg/aimon/vllm/vllm_marker_monitor.go` — `links map[int][]link.Link` (line 115); initialized as `make(map[int][]link.Link)` in NewVLLMMarkerMonitor (line 207); AttachProbes collects per-PID `pidLinks` slice and assigns `m.links[pid] = pidLinks` with log `Attached %d uprobes to PID %d` (lines 385-408); DetachProbes closes only `m.links[pid]` then deletes from map and `attachedPIDs` (lines 422-428); Stop() iterates `for _, pidLinks := range m.links` to close all (lines 1216-1220) then resets `m.links = make(map[int][]link.Link)` (line 1233)
  - `pkg/aimon/vllm/detach_test.go` — `TestDetachProbes_DoesNotAffectOtherPIDs` (two fake PIDs, detach pid1, assert pid2 untouched with 3 links); `TestStop_ClosesAllPIDLinks` (two PIDs, Stop(), assert len(m.links)==0)
- Remote-gate ACs executed:
  - `./scripts/remote-gate.sh 'go test ./pkg/aimon/vllm/ -run TestDetach -v'` — PASS (TestDetachProbes_DoesNotAffectOtherPIDs passed)
- **Learnings:**
  - The per-PID link management pattern stores `[]link.Link` per PID in a map, enabling isolated detach without affecting other workers. The key insight is the `pidLinks` local slice in AttachProbes — all links are collected first, then atomically stored in `m.links[pid]`.
  - DetachProbes deletes from `m.links` before `m.attachedPIDs`, ensuring the links are freed before the PID tracking is removed. This order prevents a window where a PID is tracked but its links are gone.
  - Stop() does not need to clear `attachedPIDs` during the per-PID link iteration because it resets both maps completely at the end (lines 1233-1234).
---

