---
id: cardinality-guards
title: Cardinality guards
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[prometheus-exporter]]"
  - "[[probes/per-pid-topk-lru]]"
  - "[[troubleshooting/troubleshoot-cardinality-explosion]]"
  - "[[plugin-health-gauge]]"
tags: [api, prometheus, phase-6]
sources:
  - pkg/gpumon/cardinality.go:54-116
  - pkg/gpumon/prometheus.go:230-235
phase_introduced: 6
---

## What it is

`BoundedLabelGuard` is a thread-safe cap-with-counter shim wrapped
around the four `(pid, kernel_name)` and `(pid, pod_name)` keyed metric
families exposed by [[prometheus-exporter]]. Once N distinct label
tuples have been observed (default cap `1024`), the (N+1)-th tuple is
dropped and accounted via `loxilb_agent_errors_total{component="cardinality"}`
plus a 1-per-minute rate-limited `slog.Warn`.

## Why it matters

Variable-cardinality labels are the canonical Prometheus failure mode:
a per-PID metric on a node that hosts a flapping job can grow its
series count without bound until the scrape blocks. Phase 6 PROD-04
D-12 fixed this by adding the guard around the four families whose
label space is workload-driven: `kernel_thread_exit_time_ns`,
`kernel_thread_execution_count`, `kernel_execution_time_seconds`, and
`process_*` per-PID families. The bypass list (D-13) keeps
`gpu_*{device_id, device_name}`, `agent_errors_total{component}`, and
`api_decode_errors_total{endpoint, error_type}` OUT of the guard
because their label space is bounded by the physical / typed-enum
surface — there is no workload-driven label explosion to defend
against. The [[plugin-health-gauge]] also bypasses the LRU explicitly
(D-13 carve-out) because the registered plugin set is finite and known
at startup.

## How it works

Cap-with-counter is NOT a recency-driven LRU (Pitfall 2): an LRU would
evict an old tuple while the underlying `*MetricVec` continues to
expose its stale value forever, defeating the bound. Cap-with-counter
sidesteps that — once the seen-set hits cap, new tuples drop and the
existing N keep updating.

`BoundedLabelGuard` lives at `pkg/gpumon/cardinality.go:54-116`:

```go
type BoundedLabelGuard struct {
    mu         sync.Mutex
    seen       map[string]struct{}
    cap        int
    metricName string
    onDrop     func(droppedLabels []string)
    lastWarnAt time.Time
}
```

`Allow(labelValues ...string)` (`pkg/gpumon/cardinality.go:88-116`) is
the choke-point. It:

1. Joins the label values with `\x00` (NUL is rejected by the
   Prometheus client so it is a safe separator).
2. Probes the seen-set under the mutex; existing tuples return
   `true`.
3. On a new tuple at capacity: invokes `onDrop(labels)` (wired to
   `recordError(ComponentCardinality, ...)`) and emits the
   rate-limited slog warning. Returns `false`.
4. On a new tuple below capacity: marks the tuple seen and returns
   `true`.

Two guards are constructed at `pkg/gpumon/prometheus.go:230-235`:

```go
e.kernelGuard  = NewBoundedLabelGuard("loxilb_agent_kernel_*", 1024, ...)
e.processGuard = NewBoundedLabelGuard("loxilb_agent_process_*", 1024, ...)
```

The cap value is a planner-chosen sane default; promotion to
`ThresholdsConfig` is deferred to a 6.x amendment if ops report the
bound. The dual signal (counter + 1/min slog) is intentional — the
counter is the high-frequency observable, the log is the
human-readable surface.

## See also

- [[prometheus-exporter]] — wraps the guarded metric families
- [[probes/per-pid-topk-lru]] — the upstream per-PID top-K analog
- [[troubleshooting/troubleshoot-cardinality-explosion]] — symptom guide
- [[plugin-health-gauge]] — explicit D-13 carve-out from the LRU
