---
id: cuda-uprobe-monitor
title: CUDA uprobe monitor
type: concept
audience: [developer, integrator]
status: stable
created: 2026-05-17
updated: 2026-05-20
related:
  - "[[cuda-uprobe-attach-set]]"
  - "[[cuda-launch-sync-pairing]]"
  - "[[cuda-graph-launch-tracking]]"
  - "[[kernel-symbolizer-lru]]"
  - "[[per-pid-topk-lru]]"
  - "[[probe-provider-interface]]"
  - "[[cuda-runtime-integration]]"
  - "[[vllm-marker-monitor]]"
  - "[[gpu-device-metrics]]"
tags: [probe, cuda, ebpf, phase-2.1, driver-api]
sources:
  - pkg/drivers/nvidia/cuda_uprobe.go
  - gpu-ebpf/programs/cuda_runtime_trace.bpf.c
phase_introduced: "2.1"
phase_extended: "09.7"
---

## What it is

The CUDA uprobe monitor is the agent's primary CUDA observability
surface, spanning both the **Runtime API** (`libcudart.so`, 35 functions,
Phase 2.1) and the **Driver API** (`libcuda.so`, 3 functions, Phase 09.7
GAP-09.6-01). It lives in `pkg/drivers/nvidia/cuda_uprobe.go` (1446 LoC)
and ships a single BPF program at `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`
(per D-01 — no separate Driver API .bpf.c) carrying both sets of SEC
handlers. Total: 38 attached functions across 7 categories plus a 3-function
Driver API memory-allocation category. The monitor consumes a single
ringbuf carrying `cuda_trace_event` records with `flags=0` for Runtime API
and `flags=1` for Driver API events; both flow into the same Go aggregator.

Originally shipped in Phase 1 with the GPU process tracker, the
monitor was refined in Phase 2.1 (METRICS-01a/b) to add the
launch-sync pairing model that produces the
`kernel_execution_time_seconds` histogram, plus the per-PID
kernel-name symbolizer and top-K LRU helpers that bound the metric
cardinality.

## Why it matters

Every GPU-side metric the wiki documents traces back to one of
this probe's handlers. Memory allocation events feed
`gpu_process_memory_*` gauges via `mem_alloc_map`; copy events
contribute to per-process traffic counters; kernel-launch + sync
events pair to produce the per-kernel execution-time histogram;
graph-launch events keep vLLM warmed-graph replay visible. The
monitor is the single most important probe on a GPU node — losing
it blinds the agent to everything happening inside vLLM workers
between the network probe (request-in) and NVML (device-level
metrics).

The monitor is also the source of truth for the `tracked_pids` map
that other CUDA-side handlers filter against, so PID-set churn
(pod restarts, vLLM worker exits) must be reflected here for the
rest of the GPU probe surface to stay accurate.

## How it works

The Go-side orchestrator (`pkg/drivers/nvidia/cuda_uprobe.go`) loads
the bpf2go-generated `cudaTraceObjects` via `ebpfLoadObjects`
(`pkg/drivers/nvidia/cuda_uprobe.go:86-91` declares the test-seam
factory vars), discovers the active `libcudart.so` path via
`/proc/<pid>/maps` scanning, and attaches uprobes / uretprobes to
each function listed in the `cudaFunctions` table
(`pkg/drivers/nvidia/cuda_uprobe.go:283-327`). The 35-function Runtime
API set covers seven categories — memory alloc/free, host-pinned alloc,
copy/memset, sync, launch, graph launch, and device management —
documented row-by-row in [[cuda-uprobe-attach-set]].

After the Runtime API attach completes, `Start()` calls
`attachDriverAPIUprobes` (`pkg/drivers/nvidia/cuda_uprobe.go:660-725`)
which discovers `libcuda.so` via the dedicated 2-tier scanner described
below and attaches 5 SEC handlers (3 entry + 2 uretprobe) against the
Driver API memory-allocation functions. Driver API attach is non-fatal:
if `libcuda.so` is absent (headless dev host with no NVIDIA driver) or
any individual handler fails to attach, the monitor continues with what
it has and the `loxilb_agent_cuda_alloc_count` metric simply stays at 0
rather than failing the whole monitor lifecycle.

### Library discovery — Runtime API (`libcudart.so`)

In the kernel, `gpu-ebpf/programs/cuda_runtime_trace.bpf.c` declares
11 BPF maps backing the probe's state machine:

- `events` — the main ringbuf delivered to userspace
  (`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:35-37`).
- `mem_alloc_map`, `malloc_pending`, `memcpy_pending`,
  `memset_pending`, `sync_pending` — per-handler pending-state
  hashes for entry/exit pairing.
- `correlation_map`, `device_context_map` — per-PID/per-stream
  correlation state.
- `tracked_pids` — the userspace-managed allowlist; non-tracked
  PIDs short-circuit out of every handler.
- `pending_launches` — keyed by `(pid, tid, stream)`; populated
  by the kernel-launch entry uprobes
  (`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:171-175`).
- `kernel_agg` — per-PID kernel-name aggregation buffer fed by
  the sync-side pairing helper.

Launch-sync pairing (Phase 2.1 METRICS-01a) is the model that
produces `kernel_execution_time_seconds`. The entry-side uprobe
for `cudaLaunchKernel` (and its 5 variants) pushes the launch
timestamp + kernel function pointer into `pending_launches`
(`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:942-952`). The
`cuda_pair_sync_to_launch` helper
(`gpu-ebpf/programs/cuda_runtime_trace.bpf.c:1121-1147`), invoked
from the three sync-entry uprobes, looks the launch back up,
computes the elapsed time, and aggregates into `kernel_agg`. See
[[cuda-launch-sync-pairing]] for the full pairing protocol.

Userspace consumes the ringbuf and dispatches events into
`processStats` and `allocations` maps under the monitor's mutex
(`pkg/drivers/nvidia/cuda_uprobe.go:221-223`). Kernel-name
resolution and cardinality control are owned by the
`kernelSymbolizer` and `kernelTopK` helpers
([[kernel-symbolizer-lru]], [[per-pid-topk-lru]]) referenced at
`pkg/drivers/nvidia/cuda_uprobe.go:237-242`.

### Library discovery — Driver API (`libcuda.so`, Phase 09.7)

`findCUDADriverLibrary` (`pkg/drivers/nvidia/cuda_uprobe.go:1248-1273`)
walks a 2-tier search path with stub-path rejection:

1. **Tier 1 — `/proc/<pid>/maps` scan via `scanProcMapsForCUDADriver`.**
   Iterates every running PID, greps for `libcuda\.so[.\d]+` mappings.
   First match wins. Any path containing `/stubs/` is skipped so the
   CUDA toolkit linker stub (`/usr/local/cuda/lib64/stubs/libcuda.so`)
   is never returned — that file exists at build time but has no runtime
   symbol resolution (D-07). Typical first match on NVIDIA-driver-installed
   hosts: `/usr/lib/x86_64-linux-gnu/libcuda.so.595.58.03`.
2. **Tier 2 — fallback path list** from
   `options.PathsConfig.CUDADriverLibSearchPaths` (default at
   `options/options.go:149`, 6 entries from `/lib/x86_64-linux-gnu/libcuda.so.1`
   down to `/usr/lib64/libcuda.so`). Each entry is `os.Stat`-checked
   and stub-rejected the same way before being returned.

Returns `(path, nil)` on success or `("", err)` on no match. The function
is panic-safe — it tolerates `/proc` read failures gracefully so unit
tests can exercise it on hosts with no CUDA driver installed (see
`pkg/drivers/nvidia/cuda_uprobe_driver_api_test.go`, Phase 09.7 D-04
test surface).

### Path A vs Path B — why ordering matters for Driver API metrics

PyTorch's CUDACachingAllocator pre-allocates ALL GPU VRAM via `cuMemAlloc_v2`
at model load (and during CUDA graph capture / KV-cache pre-fill). Steady-state
inference reuses this pre-allocated pool with zero new `cuMemAlloc_v2` calls.
The implication for observability:

- **Path A (agent first, then vLLM):** uprobes attach BEFORE the
  `cuMemAlloc_v2` burst — counted into `cuda_alloc_count`. Phase 09.7
  validated this on AWS g5.xlarge + Qwen3-0.6B: `cuda_alloc_count=221`,
  `cuda_active_alloc_bytes/nvml_gpu_memory_used = 94.7%` (within ±80%
  tolerance). Counts are unchanged across 100 inferences — confirms the
  steady-state pool-reuse behaviour.
- **Path B (vLLM first, then agent):** uprobes attach AFTER the pool is
  populated. The `cuMemAlloc_v2` burst is missed; `cuda_alloc_count`
  stays at 0 even with healthy uprobes. The Phase 09.7-03 D-04 assertion
  uses absolute count (`> 0`) rather than monotonic delta precisely
  because the delta-during-inference is always 0 regardless of which path
  produced the snapshot.

See `.planning/phases/09.7-cuda-driver-api-probe-fix/09.7-03-SUMMARY.md`
for the closed-out validation numbers.

## When to use

Three observation surfaces sit side-by-side on a GPU node; pick the
one whose granularity matches the question you are asking:

- **CUDA uprobe monitor (this note)** — framework-agnostic attach to
  `libcudart.so` with per-PID kernel-launch granularity; observes any
  CUDA workload, not just vLLM. Prefer this when the workload uses
  CUDA but does not (or cannot) load `libvllm_markers.so`.
- **vLLM marker monitor** (see [[vllm-marker-monitor]] —
  `pkg/aimon/vllm/vllm_marker_monitor.go`) — precise inference-
  lifecycle phases (prefill, decode, sample); vLLM-specific; requires
  the marker library injected via `LD_PRELOAD`. Prefer this when the
  workload is vLLM and request-lifecycle phase resolution matters
  more than CUDA-call granularity.
- **NVML device polling** (see [[gpu-device-metrics]]) — device-level
  health (temperature, power, ECC, throttling) at coarse poll
  cadence with no per-PID granularity. Prefer this when the question
  is about the device, not the workload.

These three surfaces compose — most production deployments enable all three.

## See also

- [[cuda-uprobe-attach-set]] — reference table of the 35 attached CUDA functions
- [[cuda-launch-sync-pairing]] — the launch/sync pairing protocol that produces kernel-time metrics
- [[cuda-graph-launch-tracking]] — `cudaGraphLaunch` handler model used by vLLM warmed-graph replay
- [[kernel-symbolizer-lru]] — per-PID func_ptr → demangled-name LRU
- [[per-pid-topk-lru]] — per-PID kernel-name top-K cardinality control
- [[vllm-marker-monitor]] — peer observation surface for vLLM request-lifecycle phases
- [[gpu-device-metrics]] — peer observation surface for device-level health via NVML polling
- [[architecture/probe-provider-interface]] — the Phase 7 contract future-relocated CUDA probes will adopt
- [[troubleshooting/troubleshoot-cuda-lib-not-found]] — diagnostic flow when uprobe attach fails (cross-cluster)
