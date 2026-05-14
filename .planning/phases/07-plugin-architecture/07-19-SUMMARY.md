---
phase: 07-plugin-architecture
plan: 19
subsystem: commonmon
tags: [cleanup, logging, cgo, dead-code, gap-closure]
requires: []
provides:
  - "emoji-free slog messages in pkg/commonmon/monitor.go"
  - "cgo preamble with no dead read_ringbuf_event helper"
affects:
  - pkg/commonmon/monitor.go
tech-stack:
  added: []
  patterns:
    - "structured-log message strings kept plain ASCII; severity carried by slog level"
    - "dead C helpers in cgo preamble removed once grep confirms zero C.* callers"
key-files:
  created: []
  modified:
    - pkg/commonmon/monitor.go
decisions: []
metrics:
  duration: ~6min
  completed: 2026-05-15
  tasks: 2
  files: 1
---

# Phase 7 Plan 19: commonmon info-level cleanups (IN-04 commonmon portion + IN-05) Summary

Closed the two info-level review findings local to `pkg/commonmon/monitor.go`: removed the dead `read_ringbuf_event` C helper from the cgo preamble (IN-05) and stripped emoji from all 17 `slog` message strings (IN-04, commonmon portion). Zero behavioral change — pure log-output hygiene and dead-code removal.

## What Was Built

- **Task 1 (IN-05):** Deleted the `read_ringbuf_event` static C function and its leading comment from the cgo `/* ... */` preamble. The function had a `return -1; // Not implemented yet` stub body and zero `C.read_ringbuf_event` callers anywhere in the file. The live sibling helpers `poll_common_probe_ringbuf` and `close_common_probe_ringbuf` were left untouched (both still present, grep count 4 across both names = 2 defs + 2 call sites).
- **Task 2 (IN-04, commonmon portion):** Removed emoji (`✅`, `⚠️`) from 17 `slog.Info`/`slog.Warn` message strings. Only the emoji character(s) and now-redundant surrounding whitespace were removed; log levels, the `[CommonMon]` prefix tag (count unchanged at 48), and all attribute key-value pairs were preserved verbatim. `git diff` is exactly 17 insertions / 17 deletions, all on `slog.Info`/`slog.Warn` lines.

## Verification

- `go build ./...` exits 0 (Darwin)
- `go vet ./pkg/commonmon/...` exits 0
- `grep -n "read_ringbuf_event" pkg/commonmon/monitor.go` returns nothing (exit 1)
- `grep -nE 'slog\.(Info|Warn|Error|Debug)\("[^"]*[^[:ascii:]]' pkg/commonmon/monitor.go` returns nothing (exit 1)
- `grep -c "\[CommonMon\]" pkg/commonmon/monitor.go` = 48 (unchanged)
- `grep -c "poll_common_probe_ringbuf\|close_common_probe_ringbuf"` = 4 (live siblings preserved)

The cgo preamble in `pkg/commonmon/monitor.go` uses `#include <bpf/...>` and is Linux-oriented; on Darwin `go build ./...` exercises the package build with the cgo path gated. The IN-05 deletion is a pure removal of an uncalled C function so it cannot break the Go build on either platform. The plan's binding gate (build + vet, both green) is satisfied.

## Deviations from Plan

None - plan executed exactly as written.

Implementation note (not a deviation): three emoji-strip edits (lines 546/554/556 — the nested `tcp_v4_connect` slog calls) did not match via the Edit tool's whitespace handling, so a byte-precise Python rewrite was used for those three lines. The result is identical to what the plan specified: emoji removed, tab indentation and surrounding text preserved, verified by the post-edit grep returning empty.

## Out of Scope / Not Touched

- `pkg/commonmon`'s pre-existing `TestMetricsLabels` panic (label-cardinality mismatch, logged in `07-plugin-architecture/deferred-items.md` under 07-09) — unrelated to this plan's emoji/dead-code edits; explicitly out of scope per the plan. Not investigated, not fixed.
- The `cuda_uprobe.go` portion of IN-04 — owned by plan 07-14, not this plan.

## Commits

- `4bf3d88` refactor(07-19): remove dead read_ringbuf_event C helper (IN-05)
- `1a6e39e` refactor(07-19): strip emoji from slog message strings (IN-04)

## Self-Check: PASSED

- `pkg/commonmon/monitor.go` — FOUND (modified)
- Commit `4bf3d88` — FOUND
- Commit `1a6e39e` — FOUND
