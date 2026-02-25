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

