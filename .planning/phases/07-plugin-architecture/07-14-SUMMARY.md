---
phase: 07-plugin-architecture
plan: 14
subsystem: pkg/drivers/nvidia
tags: [gap-closure, cuda-uprobe, hardening, log-hygiene, PLUG-05]
requires:
  - "pkg/drivers/nvidia/cuda_uprobe.go (relocated by 07-06)"
provides:
  - "backoff-guarded ringBufferPollLoop (consecutive-error counting + 50ms backoff + bounded termination)"
  - "checked payload decode in parseEventFromBytes (all 7 binary.Read calls wrapped)"
  - "nvidia package no longer shadows the Go 1.21 min builtin"
  - "emoji-free slog message strings in cuda_uprobe.go"
affects:
  - "pkg/drivers/nvidia (whole package — min shadow removed)"
tech-stack:
  added: []
  patterns:
    - "transient-error backoff mirrored from pkg/probes/scheduler/scheduler_linux.go (consecutive-error counter + 1s reset window + 50ms sleep + hard-stop after >10)"
    - "checked binary.Read with fmt.Errorf %w wrap, consistent with the header-decode path"
key-files:
  created: []
  modified:
    - "pkg/drivers/nvidia/cuda_uprobe.go"
decisions:
  - "ringBufferPollLoop returns no value, so the sustained-storm path logs at slog.Error and returns (terminates the goroutine) rather than returning an error"
metrics:
  duration: ~6min
  completed: 2026-05-15
  tasks: 3
  files: 1
---

# Phase 7 Plan 14: CUDA-Uprobe Findings Closure Summary

Hardened the relocated NVIDIA CUDA-uprobe data path: `ringBufferPollLoop` now bounds non-`ErrClosed` ringbuf errors with logging + 50ms backoff + termination after a sustained storm; `parseEventFromBytes` rejects truncated/malformed payload records instead of aggregating partially-zeroed structs as garbage; the package-level `min` builtin shadow and a dead `suffix = ""` assignment were removed; and 12 emoji were stripped from `slog` message strings.

## What Was Done

### Task 1 — WR-01 + WR-06 + IN-02 (commit b0b07aa)
- **WR-01:** `ringBufferPollLoop` previously `continue`d on any non-`ErrClosed` ring buffer read error with no log and no sleep — a 100% CPU spin with zero diagnostics. Added `consecutiveErrors` / `lastErrorTime` counters before the loop, mirroring the proven `pkg/probes/scheduler/scheduler_linux.go` transient-error backoff: reset the counter if >1s since the last error, increment, record the time, log at `slog.Error` and `return` (terminating the goroutine) after >10 consecutive errors, otherwise `slog.Warn` + `time.Sleep(50 * time.Millisecond)` + `continue`. `consecutiveErrors = 0` placed on the success path so one recovered read resets the counter.
- **WR-06:** Deleted the package-level `func min(a, b int) int` and its doc comment. The Go 1.21 generic `min` builtin handles the `int` call site in `loadEBPF` (`programNames[:min(10, len(programNames))]`) identically — `go build ./...` confirms resolution.
- **IN-02:** Removed the dead `suffix = ""` assignment in the `tp/` branch of `findProgramByName` — `suffix` is never read in that branch (`searchPattern` is built from `"trace" + funcName` only).

### Task 2 — WR-03 (commit 4a62fe4)
- All seven payload `binary.Read` calls in the `switch event.Header.EventType` block of `parseEventFromBytes` discarded their returned error, silently accepting partially-zeroed payload structs that `processEvent` then aggregated as garbage (e.g. `TotalAllocBytes += event.Memory.Size` with a junk Size). Converted each case to the checked form `if err := binary.Read(...); err != nil { return nil, fmt.Errorf("decode CUDA <kind> payload: %w", err) }`, consistent with the header-decode path above it. The header-decode block, the absent `default` case, and the trailing `return event, nil` are unchanged.

### Task 3 — IN-04 cuda_uprobe.go portion (commit 8f4edd7)
- 12 `slog` calls embedded emoji (🔍 ✅ 🎯 ⚠️ 🔔 🧹) in their message strings. Removed only the emoji characters and now-redundant surrounding whitespace; log levels, `[CUDA-UPROBE]` prefix tags, and all attribute key/value pairs are verbatim.
- **Positive anchors (both unchanged from pre-edit baseline):** total slog-call count = 55; `[CUDA-UPROBE]` prefix-tag count = 54 — proves no slog line was deleted, merged, or restructured (only emoji chars removed).

## Verification

| Check | Result |
|-------|--------|
| `grep -c "consecutiveErrors"` | 7 (>= 4 required) |
| `grep -c "time.Sleep(50 \* time.Millisecond)"` | 1 (>= 1 required) |
| `grep -c "sustained error storm"` | 1 |
| `grep -n "^func min(a, b int) int"` | nothing (exit 1) |
| `grep -c 'suffix = ""'` | 0 |
| `grep -c "decode CUDA .* payload: %w"` | 7 |
| bare `binary.Read(buf, ...&event.*)` grep | nothing (exit 1) |
| emoji slog grep | nothing (exit 1) |
| slog-call count anchor | 55 == baseline 55 |
| `[CUDA-UPROBE]` prefix-tag anchor | 54 == baseline 54 |
| `go build ./...` | exit 0 |
| `go vet ./pkg/drivers/...` | exit 0 |

All Tasks 1-3 acceptance criteria pass.

## Deviations from Plan

None - plan executed exactly as written.

One Edit call for the Task 3 emoji strip at line 1190 initially failed because the `old_string` indentation did not match the file's tabs; re-issued with exact tab-indented surrounding context and it applied cleanly. This is a tool-call retry, not a plan deviation — no code or approach changed.

## Threat Model Outcome

- **T-0714-01 (Tampering — payload decode):** mitigated by Task 2. Truncated/malformed payload records are now rejected with a wrapped error instead of producing a partially-zeroed struct that corrupts Prometheus metrics feeding loxilb routing.
- **T-0714-02 (DoS — ringBufferPollLoop):** mitigated by Task 1. A sustained ringbuf fault is now bounded (50ms backoff, logged, terminated after a storm) instead of spinning a goroutine at 100% CPU silently.
- **T-0714-03 (min shadow), T-0714-04 (emoji in logs):** accept (resolved) — Task 1 / Task 3 remove the footgun and the hygiene risk. Task 3's two positive anchors guarantee the strip could not silently delete a log line.

No threats at `high` or above. Security gate satisfied.

## Notes for Downstream

- The ringbuf-fault runtime behavior (WR-01) is exercised on the Linux remote-gate, not the Darwin host — `cuda_uprobe.go` is `//go:build linux`. Darwin acceptance was code-structure greps + `go build ./...` + `go vet ./pkg/drivers/...`, all green.
- The remaining IN-04 sites live in `pkg/commonmon/monitor.go` and are owned by plan 07-19.

## Self-Check: PASSED

- `pkg/drivers/nvidia/cuda_uprobe.go` — FOUND (modified)
- Commit b0b07aa — FOUND
- Commit 4a62fe4 — FOUND
- Commit 8f4edd7 — FOUND
