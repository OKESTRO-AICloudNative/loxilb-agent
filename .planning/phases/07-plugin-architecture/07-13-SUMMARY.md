---
phase: 07-plugin-architecture
plan: 13
subsystem: probes
tags: [bugfix, goroutine-leak, gap-closure, scheduler-probe, memory-probe, thermal-probe]
requires:
  - "pkg/probes/probe.go ProbeProvider interface (07-02)"
  - "pkg/probes/{scheduler,memory,thermal} reference probes (07-09/07-10/07-11)"
provides:
  - "watcherDone-channel ctx-watcher in all three probe readEvents loops — terminates on every return path"
  - "Stats() accessor on schedulerProbe/memoryProbe/thermalProbe — eventsDropped/parseErrors no longer write-only"
  - "LoadProbes/AttachProbes ctx params documented as interface-mandated, reserved-for-future-use"
affects:
  - "probes.Registry.DetachAll shutdown path — Start() can no longer hang on DetachProbes-without-ctx-cancel"
tech-stack:
  added: []
  patterns:
    - "watcherDone cancellation channel: defer close(watcherDone) ordered AFTER defer wg.Wait() so LIFO runs close first, unblocking the watcher before wg.Wait()"
key-files:
  created: []
  modified:
    - pkg/probes/scheduler/scheduler_linux.go
    - pkg/probes/memory/memory_linux.go
    - pkg/probes/thermal/thermal_linux.go
decisions: []
metrics:
  duration: ~8min
  completed: 2026-05-15
---

# Phase 7 Plan 13: Probe readEvents CR-02/WR-04/WR-05 Gap Closure Summary

Closes the CR-02 ctx-watcher goroutine leak / `Start()`-hang defect and the WR-04 dead-atomic-field / WR-05 unused-`ctx` maintenance hazards across the scheduler, memory, and thermal reference probe packages — all three `_linux.go` files share the identical patterns, so they were fixed together under one executor.

## What Was Done

### Task 1 — CR-02 ctx-watcher goroutine leak (commit aa56c92)

The `readEvents` ctx-watcher goroutine previously only unblocked on `<-ctx.Done()`. On the second exit path — `rb.Read()` returns `ringbuf.ErrClosed` while `ctx.Err() == nil` (an external `DetachProbes`, reachable via `Registry.DetachAll`) — the loop returned immediately, leaving the watcher blocked forever and `defer wg.Wait()` deadlocked, hanging `Start()` and breaking the Phase 6 PROD-01 10s shutdown bound.

Fix: replaced the bare `<-ctx.Done()` watcher with a `select` on `ctx.Done()` / a new `watcherDone` channel, and added `defer close(watcherDone)` ordered AFTER `defer wg.Wait()` in source order — Go LIFO defer execution runs `close(watcherDone)` first, unblocking the watcher, then `wg.Wait()` returns. Applied verbatim (per 07-REVIEW.md CR-02 lines 133-147) to all three `_linux.go` files.

### Task 2 — WR-04 dead atomic fields + WR-05 unused-ctx smell (commit a40fe67)

WR-04: `eventsDropped`/`parseErrors atomic.Uint64` fields were written in `readEvents` but never read by production code (only the `*_test.go` files reference them directly, so they could not simply be deleted). Added an exported `Stats() (eventsDropped, parseErrors uint64)` accessor on each probe struct — the fields now have a consuming reader and are no longer write-only dead state.

WR-05: `LoadProbes(ctx)` / `AttachProbes(ctx)` accept a `ctx` they never use (BPF load + kprobe attach are blocking, non-cancellable). The param is mandated by `probes.ProbeProvider` so it cannot be dropped — appended a doc-comment sentence to all six methods documenting it as interface-mandated and reserved for a future cancellable-load implementation.

## Verification

All gates green on the Darwin dev host:

- `go build ./...` — exits 0
- `go build ./pkg/probes/memory/` — exits 0 (hard binding gate; compile-verifies the CR-02 + WR-04/WR-05 memory-probe edits — replaces the removed stale carve-out)
- `go vet ./pkg/probes/...` — exits 0
- `go test ./pkg/probes/... -count=1` — `ok` for `pkg/probes`; `pkg/probes/{scheduler,memory,thermal}` show `[no test files]` on Darwin because their `*_test.go` files are `//go:build linux` (expected per plan — the binding test gate runs on the Linux remote-gate)
- Task 1 grep acceptance: `watcherDone` count = 4 in each file (>= 3 required); `defer wg.Wait()` on a lower line number than `defer close(watcherDone)` in all three
- Task 2 grep acceptance: `Stats()` accessor count = 1 per file; `reserved for a future cancellable-load` count = 2 per file (LoadProbes + AttachProbes)

Linux runtime verification of the 10s-shutdown bound is human-required and is already tracked in `07-VERIFICATION.md` `human_verification` item #1 — out of this plan's automated scope. The `memory_test.go:56` overflow logged in `deferred-items.md` was confirmed already-resolved in the current tree (the line is the correctly-cast `uint16(int16(-100))` form), so this plan carried no carve-out for it.

## Deviations from Plan

None — plan executed exactly as written.

## Self-Check: PASSED

- `pkg/probes/scheduler/scheduler_linux.go` — FOUND
- `pkg/probes/memory/memory_linux.go` — FOUND
- `pkg/probes/thermal/thermal_linux.go` — FOUND
- Commit `aa56c92` (Task 1) — FOUND
- Commit `a40fe67` (Task 2) — FOUND
