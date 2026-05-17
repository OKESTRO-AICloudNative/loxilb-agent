---
id: vllm-integration
title: vLLM inference engine integration
type: concept
audience: [integrator, developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[probes/vllm-marker-monitor]]"
  - "[[probes/vllm-marker-attach-set]]"
  - "[[integrations/vllm-marker-injection-ld-preload]]"
  - "[[integrations/vllm-marker-library]]"
  - "[[integrations/vllm-distributed-context]]"
  - "[[triton-integration-planned]]"
tags: [integration, vllm, phase-1]
sources:
  - pkg/aimon/vllm/vllm_marker_monitor.go
  - pkg/aimon/vllm/vllm_marker_monitor.go:341-414
  - pkg/aimon/vllm/vllm_marker_monitor.go:610-659
  - ai-framework-markers/vllm/vllm_markers.h
  - ai-framework-markers/vllm/vllm_markers.c
  - docs/VLLM_PROBE/VLLM_INTEGRATION_REVIEW.md
phase_introduced: 1
---

## What it is

vLLM is the primary AI workload the agent is built to observe. The
integration is uprobe-based: the agent attaches eBPF uprobes against
21 no-op marker functions exported from `libvllm_markers.so`, a
small C library that vLLM workers `LD_PRELOAD` into their address
space. The agent observes the vLLM request lifecycle (arrival,
schedule, prefill, decode, sample, completion) plus model-forward
internals (attention, KV cache) without modifying a single line of
vLLM source. The 21 marker symbols are listed in
`[[integrations/vllm-marker-library]]` and enumerated as uprobe
attach targets in `[[probes/vllm-marker-attach-set]]`.

The integration boundary is asymmetric: vLLM has no awareness of the
agent. vLLM workers call into the marker library as if it were
ordinary instrumentation (the markers are no-ops absent a uprobe);
the agent attaches independently and silently observes. If the
agent crashes or the uprobes detach, vLLM continues uninterrupted.

## Why it matters

The agent's vLLM signal feeds three downstream consumers:

1. The `vllm_lifecycle_*` and `vllm_phase_*` Prometheus metric
   families (Grafana dashboards depend on these for the
   `vllm-inference` and `vllm-markers` panels).
2. The Phase 8.5 slim event correlator, which builds per-request
   lifecycle counters fed by marker events.
3. The composite health score consumed by loxilb — vLLM in-flight
   request counts and per-phase latencies inform the routing-time
   spare-capacity estimate.

Without this integration, the agent sees only device-level metrics
(GPU utilization, memory) and cannot answer "is this endpoint slow
because of model-forward time, schedule contention, or KV-cache
churn?" The vLLM integration is what makes the agent
*inference-aware* rather than device-aware.

## How it works

The agent-side consumer is `pkg/aimon/vllm/vllm_marker_monitor.go`,
which implements the `FrameworkMonitor` interface (see
`[[probes/vllm-marker-monitor]]` for the probe deep-dive).
Lifecycle:

1. `Initialize` loads the BPF object that defines the 21 SEC
   handlers.
2. `AttachProbes(pid)` at
   `pkg/aimon/vllm/vllm_marker_monitor.go:341-414` resolves the
   in-process `libvllm_markers.so` (via `/proc/<pid>/maps`) and
   attaches uprobes to each of the 21 marker symbols. Attachment
   is per-PID — the agent discovers new vLLM workers via periodic
   process scans.
3. `Start(ctx)` at
   `pkg/aimon/vllm/vllm_marker_monitor.go:610-659` opens the BPF
   ring buffer and forks `readEvents` + `processEvents` goroutines.
4. Events flow: BPF uprobe → ringbuf → parse → AIFrameworkEvent →
   per-phase Prometheus collectors + correlator.

Operator-side wiring is documented in
`[[integrations/vllm-marker-injection-ld-preload]]`:

- The DaemonSet ships an `initContainer` that copies
  `libvllm_markers.so` to a hostPath (`manifests/daemonset.yaml:41-52`).
- vLLM pods mount that hostPath and set `LD_PRELOAD=…/libvllm_markers.so`
  (`manifests/sample-vllm-deployment.yaml:83-84`).

The marker library itself is small and well-typed; the public
header is `ai-framework-markers/vllm/vllm_markers.h` and the C
implementation is `ai-framework-markers/vllm/vllm_markers.c`. Each
function is `noinline` + `used` + memory-barriered so the compiler
cannot inline or eliminate them, guaranteeing stable attach
targets. Historical design context is at
`docs/VLLM_PROBE/VLLM_INTEGRATION_REVIEW.md`.

Distributed context (multi-GPU, multi-node, tensor/pipeline
parallel) is propagated via the `vllm_distributed_ctx_t` struct —
see `[[integrations/vllm-distributed-context]]`.

## See also

- [[probes/vllm-marker-monitor]] — the agent-side uprobe consumer
- [[probes/vllm-marker-attach-set]] — the 21 attached symbols
- [[integrations/vllm-marker-injection-ld-preload]] — operator-side LD_PRELOAD wiring
- [[integrations/vllm-marker-library]] — the C marker library source
- [[integrations/vllm-distributed-context]] — multi-GPU/multi-node context propagation
