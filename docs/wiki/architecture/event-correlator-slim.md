---
id: event-correlator-slim
title: Slim event correlator
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[metrics-registry]]"
  - "[[probes/vllm-marker-monitor]]"
  - "[[decisions/decision-event-correlator-simplification]]"
tags: [concept, vllm, phase-8.5]
sources:
  - pkg/aimon/common/event_correlator.go:25-119
phase_introduced: 8.5
---

## What it is

The slim event correlator (`pkg/aimon/common/event_correlator.go`) is
the Phase 8.5 simplification of the previous request-lifecycle
tracker. It is roughly 100 lines of Go — `sync.Map[requestKey]time.Time`
plus four `atomic` counters — and feeds the `vllm_active_requests`
gauge by counting Arrive / Complete / Preempt transitions emitted by
the vLLM marker monitor.

## Why it matters

The pre-Phase-8.5 correlator was 466 lines and tried to do session
binding, batch correlation, and partial-event recovery. It was
expensive to maintain and the agent never used most of what it
computed. The slim version covers exactly what the agent reads —
active-request counts and per-state totals — and nothing else. The
simplification reduced the code by ~88% and removed an entire class
of races around the per-batch state machine. The `metrics-registry`
gauges feed Grafana dashboards that consume only the slim outputs.

## How it works

The struct (`pkg/aimon/common/event_correlator.go:32-45`):

```go
type EventCorrelator struct {
    timeout     time.Duration
    maxRequests int

    seen       sync.Map     // requestKey → time.Time (arrival timestamp)
    activeReqs atomic.Int64
    total      atomic.Uint64
    completed  atomic.Uint64
    preempted  atomic.Uint64
    timedOut   atomic.Uint64
}
```

`requestKey` (`pkg/aimon/common/event_correlator.go:26-30`) is the
composite of `(RequestIDHigh, RequestIDLow, PID)`.

Five public methods:

- `NewEventCorrelator(timeout, maxRequests)` (`:50-61`) — defaults
  timeout to 5 minutes; `maxRequests` is accepted for API compatibility
  but the slim path does not enforce an LRU cap.
- `ProcessEvent(e)` (`:67-89`) — handles three event types:
  - `EventRequestArrive`: `seen.LoadOrStore(key, time.Now())`. On
    first insert, increment `activeReqs` and `total`.
  - `EventRequestComplete`: `seen.LoadAndDelete(key)`. On hit,
    decrement `activeReqs` and increment `completed`.
  - `EventRequestPreempt`: same as Complete but increments
    `preempted`. Other event types are no-ops.
- `GetActiveRequests()` (`:92-94`) — returns `int(activeReqs.Load())`.
  Feeds `vllm_active_requests`.
- `GetStatistics()` (`:99-101`) — returns `(total, completed,
  preempted, timedOut, evicted)`. The 5th element is always 0 (no LRU
  eviction in the slim path).
- `CleanupStale()` (`:105-119`) — iterates `seen.Range`, deletes
  entries older than `timeout`, decrements `activeReqs` and
  increments `timedOut` per removal. Returns count removed. Called on
  a janitor ticker so the gauge does not leak when a Complete event
  is dropped.

The slim correlator does NOT maintain batch state, does NOT join
events into sessions, and does NOT enforce per-PID quotas. It is a
counting-state machine and nothing more — see the Phase 8.5 ADR
[[decisions/decision-event-correlator-simplification]] for the
trade-offs.

## See also

- [[metrics-registry]] — the gauges this correlator feeds
- [[probes/vllm-marker-monitor]] — the upstream ringbuf event source (cross-cluster)
- [[decisions/decision-event-correlator-simplification]] — Phase 8.5 D-02 ADR (cross-cluster)
