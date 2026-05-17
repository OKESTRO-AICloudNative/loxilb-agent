---
id: vllm-distributed-context
title: vLLM distributed context propagation
type: concept
audience: [integrator]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[integrations/vllm-marker-library]]"
  - "[[integrations/vllm-integration]]"
  - "[[probes/vllm-marker-monitor]]"
tags: [integration, vllm, phase-1]
sources:
  - ai-framework-markers/vllm/vllm_markers.h:44-53
  - ai-framework-markers/vllm/vllm_markers.h:55-66
  - ai-framework-markers/vllm/vllm_markers.c:28-29
  - ai-framework-markers/vllm/vllm_markers.c:78-87
phase_introduced: 1
---

## What it is

The vLLM distributed context is a small struct vLLM passes to the
marker library once at worker startup. The struct captures the
worker's position in the tensor-/data-/pipeline-parallel layout —
which device it owns, which NUMA node it lives on, and which cluster/
node it belongs to. The agent reads this context through the marker
ring buffer so per-event Prometheus labels can attribute work to the
right worker without requiring a separate Kubernetes lookup.

The struct is defined at `ai-framework-markers/vllm/vllm_markers.h:44-53`:

```c
typedef struct {
    uint32_t tp_rank;       /* Tensor parallel rank (0 to tp_size-1) */
    uint32_t dp_rank;       /* Data parallel rank (0 to dp_size-1) */
    uint32_t pp_rank;       /* Pipeline parallel rank (0 to pp_size-1) */
    uint32_t world_size;    /* Total world size (tp * dp * pp) */
    uint32_t device_id;     /* CUDA device ordinal */
    uint32_t numa_node;     /* NUMA node (optional, 0 if unknown) */
    char cluster_id[64];    /* Cluster identifier string */
    char node_id[64];       /* Node/hostname identifier */
} vllm_distributed_ctx_t;
```

## Why it matters

vLLM's actual processing topology — which worker is responsible for
which slice of an inference batch — is invisible from outside the
process unless vLLM tells you. The agent has access to the PID, the
GPU device, and (via Kubernetes informer) the pod, but the
*intra-deployment* worker role (which tensor-parallel slot? which
pipeline stage?) is not derivable from any of those. The
`vllm_distributed_ctx_t` is the canonical place this metadata lives.

For multi-GPU deployments this matters because:

- Phase-latency outliers in `vllm_phase_metrics` are meaningful only
  when bucketed by `tp_rank` / `pp_rank` — otherwise a single slow
  tensor-parallel worker looks like generalized slowness.
- KV-cache hit-rate metrics scoped by `dp_rank` reveal whether
  load balancing is honoring affinity hints.
- Cross-node latency in pipeline-parallel deployments is only
  attributable when `node_id` flows with each event.

For single-GPU deployments the context is effectively empty
(all-zero plus default cluster/node strings), and the integration
behaves exactly like the simple case — no consumer code special-
cases the distributed fields.

## How it works

Storage is thread-local. The marker library defines
`__thread vllm_distributed_ctx_t g_ctx` at
`ai-framework-markers/vllm/vllm_markers.c:28-29`. Thread-local
storage is necessary because vLLM worker pools are multi-threaded;
each worker thread initializes its own context once during process
startup.

Initialization is via `vllm_markers_init(const vllm_distributed_ctx_t* ctx)`
at `ai-framework-markers/vllm/vllm_markers.c:78-87`. The vLLM
worker calls this once *after* the parallel groups are initialized
(so `tp_rank` and friends are settled) and *before* any marker
function fires. If `ctx == NULL`, the library zero-initializes;
otherwise it `memcpy`s the caller's struct into thread-local
storage.

The header documentation at
`ai-framework-markers/vllm/vllm_markers.h:55-66` codifies the
contract: thread-safe to call from any thread, expected once per
process at startup.

The agent side reads the distributed-context fields out of the
ring-buffer events emitted by individual marker uprobe handlers
(the BPF-side handlers copy the thread-local context into each
event record). Per-event distributed context flows into the
`AIFrameworkEvent` parsed by
`pkg/aimon/vllm/vllm_marker_monitor.go` and into Prometheus
collectors keyed by `tp_rank` / `pp_rank` / `dp_rank` where
appropriate.

## See also

- [[integrations/vllm-marker-library]] — the library that exposes `vllm_markers_init`
- [[integrations/vllm-integration]] — vLLM as primary AI workload
- [[probes/vllm-marker-monitor]] — the agent-side consumer that surfaces the context in events
