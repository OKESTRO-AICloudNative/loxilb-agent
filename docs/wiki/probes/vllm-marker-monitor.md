---
id: vllm-marker-monitor
title: vLLM marker monitor
type: concept
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-18
related:
  - "[[vllm-marker-attach-set]]"
  - "[[vllm-marker-reconnect]]"
  - "[[vllm-hello-monitor]]"
tags: [probe, vllm, ebpf]
sources:
  - pkg/aimon/vllm/vllm_marker_monitor.go
  - gpu-ebpf/programs/vllm_marker_uprobe.bpf.c
  - ai-framework-markers/vllm/vllm_markers.c
phase_introduced: 1
---

## What it is

The vLLM marker monitor is a per-PID uprobe monitor that attaches to
21 SEC handlers in the `libvllm_markers.so` library injected into
each vLLM worker via `LD_PRELOAD`. The Go side lives at
`pkg/aimon/vllm/vllm_marker_monitor.go` (1329 LoC); the kernel side
at `gpu-ebpf/programs/vllm_marker_uprobe.bpf.c` (21 SEC
declarations); the marker library source at
`ai-framework-markers/vllm/vllm_markers.c` provides the attach
targets the uprobes hook.

Phase 1 shipped the monitor; Phase 7 refined the metrics surface to
emit through the shared `pkg/aimon/common` metrics registry; Phase
9.1 redesigned the reconnect logic for hermetic testability
([[vllm-marker-reconnect]]).

## Why it matters

The monitor is the only path the agent has into vLLM's request-
lifecycle and scheduler internals. It produces all of the
`vllm_*_phase_seconds` histograms (prefill, decode, attention,
forward, sample, draft) and the request-lifecycle counters
(arrive, complete, preempt). The cross-layer correlator
([[architecture/event-correlator-slim]]) joins these events with
network-probe TCP events to attribute per-request latency back to
specific GPU phases.

Without the marker monitor the agent can still report device-level
health from NVML and per-process memory from the CUDA uprobe — but
it loses all visibility into _what_ vLLM is doing inside each
worker. That makes load-balancing decisions (which endpoint gets
the next request) far less informed.

## How it works

Lifecycle (`pkg/aimon/vllm/vllm_marker_monitor.go:610-653`):

1. `Initialize` constructs the BPF collection and the shared
   `pkg/aimon/common` metrics registry.
2. `Start` discovers existing Python processes that have loaded
   `libvllm_markers.so` by scanning `/proc/<pid>/maps`
   (`pkg/aimon/vllm/vllm_marker_monitor.go:471-510`). For each
   match it resolves the library's on-disk path via
   `extractLibraryPath` (`pkg/aimon/vllm/vllm_marker_monitor.go:519-535`),
   then attaches a uprobe per SEC handler keyed by PID.
3. `Start` launches four goroutines under a WaitGroup
   (`pkg/aimon/vllm/vllm_marker_monitor.go:644-649`): `readEvents`
   for the ringbuf consumer, `processEvents` for the type dispatch,
   `periodicProcessDiscovery` for new-PID attachment, and
   `periodicCleanup` for correlator eviction.

Ringbuf reader (`pkg/aimon/vllm/vllm_marker_monitor.go:660-770`):

- `Read()` returns a `ringbuf.Record`; the record's `RawSample` is
  decoded by type-dispatched parsers.
- Heartbeat logging every 10K reads emits an `events_received` /
  `parse_errors` / `events_dropped` / `reconnects` snapshot.
- Errors are classified as transient (`io.EOF`, or repeated within
  1 second) versus persistent; transient errors enter a backoff
  cycle of `[50 ms, 500 ms, 5 s]` capped at
  `maxReconnectAttempts` (default 3) before
  `reconnectRingBuffer` is invoked — see [[vllm-marker-reconnect]].
- Reader recreation goes through a factory-pattern indirection — the `ringBufFactory` function-typed field (`pkg/aimon/vllm/vllm_marker_monitor.go:136`, default-wired at `:207`, invoked at `:823`) — so reconnect rebuilds the reader without reloading the eBPF ELF and tests can inject a fake reader. See [[vllm-marker-reconnect]].

Type dispatch (`pkg/aimon/vllm/vllm_marker_monitor.go:1019`):

- `processEvents` consumes from the `eventCh` channel populated by
  the ringbuf reader.
- A type switch on the decoded event delivers each lifecycle phase
  to its matching metrics handler, updating
  `common.VLLMMetrics` collectors. The cross-layer correlator gets
  a parallel copy via `pkg/aimon/common`'s `EventCorrelator`.

PID attachment state lives in `attachedPIDs`
(`pkg/aimon/vllm/vllm_marker_monitor.go:156`); reattach on PID
churn happens in `periodicProcessDiscovery`. The `links` map
(`pkg/aimon/vllm/vllm_marker_monitor.go:120`) holds per-PID
`link.Link` slices so detachment on PID exit is clean.

## See also

- [[vllm-marker-attach-set]] — the 21 SEC handlers grouped by lifecycle phase
- [[vllm-marker-reconnect]] — the Phase 9.1 reconnect-logic redesign
- [[vllm-hello-monitor]] — the 1-handler verification probe used before turning on the 21 markers
- [[architecture/event-correlator-slim]] — the cross-layer correlator that consumes these events (cross-cluster)
- [[architecture/metrics-registry]] — the shared Prometheus registry the monitor writes through
- [[integrations/vllm-integration]] — the deployment surface integrators must wire (cross-cluster)
- [[integrations/vllm-marker-injection-ld-preload]] — the LD_PRELOAD mechanism the marker library uses
