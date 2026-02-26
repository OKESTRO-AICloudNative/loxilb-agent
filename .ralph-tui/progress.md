# Ralph Progress Log

This file tracks progress across iterations. Agents update this file
after each iteration and it's included in prompts for context.

## Codebase Patterns (Study These First)

*Add reusable patterns discovered during development here.*

- **unsafe.Sizeof for BPF struct constants**: Use `const aiEventHeaderSize = int(unsafe.Sizeof(EventHeader{}))` to derive header sizes from Go struct layout at compile time. Cross-check with C via `make check-sizes` in `gpu-ebpf/`. Zero runtime cost — `unsafe.Sizeof` is a compile-time constant expression.
- **remote-gate.sh rsync exclusion**: Symlinks that point outside the repo (e.g., `3rdparty/vllm -> ../../vllm`) must be excluded from rsync sync to avoid "cannot delete non-empty directory" errors when the remote has a real directory where the local has a symlink. Use `--exclude='3rdparty/vllm'` (without trailing slash for symlink matching).
- **WaitGroup-based graceful shutdown**: For monitors with multiple goroutines, use `sync.WaitGroup` with `wg.Add(N)` before launching goroutines and `defer m.wg.Done()` as the first statement in each goroutine. In Stop(), use a `waitCh` channel pattern: `go func() { m.wg.Wait(); close(waitCh) }()` with `select { case <-waitCh: case <-time.After(5*time.Second): }` to impose a timeout. eBPF resource cleanup must happen AFTER the WaitGroup completes. Use `go.uber.org/goleak` in tests to verify no goroutine leaks.
- **Mock ringbuf for stop tests**: Use a `mockRingBufReader` that blocks on `Read()` until `Close()` is called (returning `ringbuf.ErrClosed`). This simulates real ring buffer blocking behavior without requiring eBPF programs. Replace periodicProcessDiscovery/periodicCleanup goroutines with lightweight `<-mon.stopCh` stubs to avoid `/proc` scanning in tests.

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

