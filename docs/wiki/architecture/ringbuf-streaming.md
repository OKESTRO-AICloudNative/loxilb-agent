---
id: ringbuf-streaming
title: Ring buffer event streaming
type: concept
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[ebpf-data-plane]]"
  - "[[probe-provider-interface]]"
tags: [concept, ebpf, linux-kernel]
sources:
  - gpu-ebpf/headers/common_probe_events.h
  - pkg/aimon/vllm/vllm_marker_monitor.go:655-735
phase_introduced: 1
---

## What it is

Ring buffer event streaming is the kernel-to-userspace push model that
every event-oriented BPF program in this agent uses to send decoded
event records to Go. A BPF `BPF_MAP_TYPE_RINGBUF` map sits between the
kernel-side program (which calls `bpf_ringbuf_reserve` / `bpf_ringbuf_submit`)
and the userspace consumer (which calls the cilium/ebpf `ringbuf.Reader`).

## Why it matters

This is the load-bearing primitive for any metric that must preserve
event identity (e.g. "vLLM request X arrived at time T with PID P,
high/low request ID H/L"). A per-CPU stats map can sum counters, but
it cannot carry per-event payloads. Without ringbuf streaming the
vLLM marker monitor could not correlate Arrive / Complete / Preempt
events to specific request IDs, the kernel-uprobe monitor could not
emit per-kernel-launch timing records, and the common-probe scheduler
/ memory / thermal probes could not surface individual context-switch,
OOM, or thermal-zone-trip events.

## How it works

Event types are declared in `gpu-ebpf/headers/common_probe_events.h`
(shared across kernel and userspace). The kernel side reserves a slot
in the ring buffer with `bpf_ringbuf_reserve(&events, sizeof(struct
common_event), 0)`, populates the fields, and submits with
`bpf_ringbuf_submit(e, 0)`. The userspace side reads records as raw
bytes and decodes them with the matching Go struct.

The canonical consumer is `VLLMMarkerMonitor.readEvents`
(`pkg/aimon/vllm/vllm_marker_monitor.go:655-735`). It loops on
`m.ringBuf.Read()`, classifies errors (io.EOF is treated as transient,
other errors trigger backoff), and reconnects via
`reconnectRingBuffer` after `maxReconnectAttempts` consecutive
transient failures (see [[probes/vllm-marker-reconnect]]).

Backpressure: when the userspace consumer is slow, the kernel side
detects ring-buffer full and drops events; the kernel-side drop counter
is exported by the per-probe collector as `events_dropped_total` (see
[[apis/probe-events-metrics]]). Push model dropping is preferred over
pulling-blocking because the kernel write context cannot afford to
wait.

The probe-side equivalent — for scheduler / memory / thermal common
probes — lives in `pkg/probes/{scheduler,memory,thermal}/` and follows
the same idiom: a `ringbufReader` interface for test seam
([[test-seam-discipline]]), a goroutine spawned by `Start(ctx, sink)`
that reads records and calls `sink.Emit`, and a clean shutdown that
drains-and-detaches on `ctx.Done()`. See the [[probe-provider-interface]]
contract for the full lifecycle.

## See also

- [[ebpf-data-plane]] — the BPF programs that produce ringbuf events
- [[probe-provider-interface]] — the Start/Sink contract probes use to push events
- [[event-correlator-slim]] — the slim Phase 8.5 consumer that uses ringbuf events for vLLM lifecycle accounting
