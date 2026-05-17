---
id: vllm-marker-reconnect
title: vLLM marker reconnect
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[vllm-marker-monitor]]"
tags: [probe, vllm, phase-9.1]
sources:
  - pkg/aimon/vllm/vllm_marker_monitor.go:791-857
phase_introduced: "9.1"
---

## What it is

The Phase 9.1-01 redesign of the vLLM marker monitor's ringbuf
reconnect path. The redesign introduced three observable properties:

1. The `ringbufReconnects` atomic counter
   (`pkg/aimon/vllm/vllm_marker_monitor.go:135`) increments once per
   successful reconnect, surfaced via the heartbeat log line and
   Prometheus.
2. A factory pattern (`ringBufFactory`) — a function-typed field
   (`pkg/aimon/vllm/vllm_marker_monitor.go:136`,
   `pkg/aimon/vllm/vllm_marker_monitor.go:207-209`) — lets tests
   inject a fake reader factory without monkey-patching package-
   private globals.
3. `t.Cleanup`-based reader close ordering in tests ensures the
   fake reader's `Close()` runs after `Read()` returns
   `ringbuf.ErrClosed`, eliminating the previous race that produced
   flaky test runs.

## Why it matters

Before Phase 9.1, ringbuf-reader reconnect was tangled into the
read loop with no test seam: any test that wanted to exercise
reconnect had to either skip the test under `-short` or accept
flakes from goroutine-shutdown races. The redesign let coverage
reach the previously-unreachable transient-error paths and brought
the monitor's hermetic-test surface in line with the Phase 9.1
[[architecture/test-seam-discipline]] convention.

Operationally, the change matters because reconnect is the only
self-healing path the monitor has between an unrecoverable ringbuf
error and a full pod restart. Closing the reader and recreating
it from the same `*ebpf.Map` preserves the BPF-side state
(`agent_stats`, `tracked_pids`) that a full eBPF reload would
destroy — so a transient ringbuf hiccup does not blow away the
PID-attachment state the marker monitor has built up since
startup.

## How it works

`reconnectRingBuffer`
(`pkg/aimon/vllm/vllm_marker_monitor.go:791-832`) is invoked from
`readEvents` after `maxReconnectAttempts` (default 3) consecutive
transient errors. The function:

1. Honours an optional cooldown via `time.After(cooldown)` —
   cancellable by `m.stopCh` or `ctx.Done()`.
2. Closes the existing `m.ringBuf` reader under `m.mu`.
3. Looks up the BPF map handle by name — `vllm_marker_events`.
   If the map handle is gone, returns false: this is the
   pod-restart signal and the caller propagates the failure.
4. Invokes `m.ringBufFactory(bpfMap)` (production:
   `ringbuf.NewReader`; tests: an injected fake) and stores the
   new reader.
5. Returns true on success; the read loop reconnects without
   reloading the eBPF ELF object.

`readEvents` itself
(`pkg/aimon/vllm/vllm_marker_monitor.go:660-770`) classifies errors:

- `io.EOF` or any error within 1 s of the previous error counts as
  transient.
- A transient run increments `consecutiveErrors` and sleeps the
  matching entry from `m.readBackoffs`
  (`[50 ms, 500 ms, 5 s]` per
  `pkg/aimon/vllm/vllm_marker_monitor.go:210`).
- Once `consecutiveErrors > maxReconnectAttempts`,
  `reconnectRingBuffer` runs. Success increments
  `m.ringbufReconnects` (`pkg/aimon/vllm/vllm_marker_monitor.go:737`)
  and resets the consecutive-error counter.

The factory indirection
(`pkg/aimon/vllm/vllm_marker_monitor.go:136,207`) is the canonical
Phase 9.1 test seam: a hermetic test sets
`monitor.ringBufFactory` to return an in-memory reader, runs the
state machine end-to-end, and inspects `ringbufReconnects` /
`eventsDropped` for the expected counts. No package-private
globals are touched; no test build tag is needed.

## See also

- [[vllm-marker-monitor]] — the monitor that owns this reconnect path
- [[architecture/test-seam-discipline]] — Phase 9.1 hermetic-test convention this redesign follows (cross-cluster)
- [[decisions/decision-test-seam-discipline]] — the architecture decision the redesign implements
