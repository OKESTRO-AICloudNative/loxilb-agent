---
id: cuda-aggregate-metrics
title: CUDA aggregate metrics (cuda_*)
type: reference
audience: [user, developer]
status: stable
created: 2026-05-17
updated: 2026-05-20
related:
  - "[[probes/cuda-uprobe-monitor]]"
  - "[[probes/cuda-uprobe-attach-set]]"
  - "[[prometheus-exporter]]"
  - "[[cardinality-guards]]"
tags: [metric, prometheus, cuda, phase-1, driver-api]
sources:
  - pkg/gpumon/prometheus.go:420-518
phase_introduced: 1
phase_extended: "09.7"
---

## What it lists

The 11 `loxilb_agent_cuda_*` per-PID series populated by the CUDA
uprobe path: cumulative bytes allocated / freed, currently active
allocation bytes, alloc / free call counts, H2D / D2H / D2D copy bytes,
synchronization call count + duration total, and the currently active
allocation count.

## Why it matters

These series turn the CUDA runtime into observable behavior per
process. Operators investigating "why is this pod's GPU memory not
shrinking?" use `cuda_active_alloc_bytes` and `cuda_active_allocations`
to identify which PID is holding allocations open. Operators tracking
H2D / D2H bandwidth use the three `cuda_memcpy_*_bytes` counters to
identify data-movement bottlenecks. All series carry per-PID labels
and are routed through [[cardinality-guards]] so a flapping PID set
cannot explode the series count.

## How it works

All series declared in `pkg/gpumon/prometheus.go:420-518`. Label shape:
`{instance, pid, device_id, pod_name, namespace}` — these are guarded
by the Phase 6 PROD-04 `processGuard` cap-with-counter.

| Metric                                          | Type  | Labels                                            | Declared at                              |
|-------------------------------------------------|-------|---------------------------------------------------|------------------------------------------|
| `loxilb_agent_cuda_total_alloc_bytes`           | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:421-428`       |
| `loxilb_agent_cuda_total_free_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:430-437`       |
| `loxilb_agent_cuda_active_alloc_bytes`          | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:439-446`       |
| `loxilb_agent_cuda_alloc_count`                 | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:448-455`       |
| `loxilb_agent_cuda_free_count`                  | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:457-464`       |
| `loxilb_agent_cuda_memcpy_h2d_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:466-473`       |
| `loxilb_agent_cuda_memcpy_d2h_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:475-482`       |
| `loxilb_agent_cuda_memcpy_d2d_bytes`            | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:484-491`       |
| `loxilb_agent_cuda_sync_count`                  | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:493-500`       |
| `loxilb_agent_cuda_sync_duration_total_ns`      | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:502-509`       |
| `loxilb_agent_cuda_active_allocations`          | Gauge | instance, pid, device_id, pod_name, namespace     | `pkg/gpumon/prometheus.go:511-518`       |

All eleven gauges hold cumulative values reported by the CUDA uprobe
path; they are NOT Counters because the eBPF/uprobe side exports
per-process snapshots that can decrease when a process exits. The
underlying probe implementation lives in
[[probes/cuda-uprobe-monitor]]; the 38 attached CUDA functions (35
Runtime API + 3 Driver API — Phase 09.7) are catalogued in
[[probes/cuda-uprobe-attach-set]].

### Source attribution: Runtime vs Driver API (Phase 09.7)

Three of the eleven gauges aggregate events from BOTH the CUDA Runtime
API (`libcudart.so`, `cudaMalloc` family) AND the CUDA Driver API
(`libcuda.so`, `cuMemAlloc_v2` family — Phase 09.7 GAP-09.6-01 closure).
The ringbuf event tags the source via `flags=0` for Runtime API and
`flags=1` for Driver API:

| Metric                                | Aggregates from |
|---------------------------------------|-----------------|
| `loxilb_agent_cuda_alloc_count`       | Runtime (`cudaMalloc`, `cudaMallocAsync`, `cudaMallocHost`, `cudaMallocManaged`) + **Driver** (`cuMemAlloc_v2`, `cuMemAllocManaged`) |
| `loxilb_agent_cuda_active_alloc_bytes`| Runtime + **Driver** allocations not yet freed |
| `loxilb_agent_cuda_free_count`        | Runtime (`cudaFree`, `cudaFreeAsync`, `cudaFreeHost`) + **Driver** (`cuMemFree_v2`) |

**Operational consequence — PyTorch / vLLM workloads:** PyTorch ≥2.0
routes ALL GPU memory allocations through `cuMemAlloc_v2` in the Driver
API. Before Phase 09.7 these three metrics stayed at 0 even under
heavy inference workloads because the agent only saw Runtime API
events. With the Driver API attach set in place, `cuda_alloc_count > 0`
is the canonical liveness signal for "Driver API uprobes are firing"
(used by the L6-CUDA validation gate in
`cicd/loxilb-ebpf-agent-aws-validation/validate-l1-l4.sh` D-04 section).

**Ordering caveat (Path A vs Path B):** PyTorch's CUDACachingAllocator
pre-allocates the entire VRAM pool via `cuMemAlloc_v2` at model load and
reuses it during steady-state inference (no new `cuMemAlloc_v2` calls
per request). To see non-zero values the agent MUST attach BEFORE the
workload starts (Path A). After warmup, these three metrics are
**steady-state constant** — a count of 221 on a fresh Qwen3-0.6B vLLM
deployment will stay at 221 across 100 inferences. See
[[probes/cuda-uprobe-monitor]] §"Path A vs Path B".

Cardinality discipline: per-PID, per-pod labels are workload-driven, so
this family routes through [[cardinality-guards]] (the `processGuard`
at `pkg/gpumon/prometheus.go:233-235`) — once 1024 distinct tuples
have been seen, the (N+1)-th is dropped and accounted via
`loxilb_agent_errors_total{component="cardinality"}`.

## See also

- [[probes/cuda-uprobe-monitor]] — upstream probe
- [[probes/cuda-uprobe-attach-set]] — 38 attached CUDA functions (35 Runtime + 3 Driver API)
- [[prometheus-exporter]] — registration site
- [[cardinality-guards]] — the LRU that bounds this family
