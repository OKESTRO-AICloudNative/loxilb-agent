# Phase 8 — loxilb-ebpf-agent Architecture & Validation Reference

**Status:** Authoritative reference for Phase 8 testbed validation
**Audience:** Operators running `cicd/loxilb-ebpf-agent-aws-validation/`, plan-phase authors, future reviewers
**Read this before** running the AWS testbed — without it, the test output is opaque.

This document captures the full agent architecture, the three observation paths (CUDA, NVML, vLLM markers), the per-event flow from kernel to Prometheus scrape, the loxilb routing-decision contract, and the practical implications for what the Phase 8 waves can and cannot validate.

---

## 1. The four layers, top to bottom

The agent is a Go userspace process that reads from three independent sensors, fuses them, and exposes a single gRPC + Prometheus contract that loxilb consumes.

```
                                   ┌─────────────────────────────────────┐
                                   │  loxilb (separate node, llb1)       │
                                   │  pulls GetEndpointHealth via gRPC   │
                                   └────────────────▲────────────────────┘
                                                    │ JSON-over-gRPC :50051
                                                    │ Phase 1 TEST-00 pins this schema
─────────────────────────────────────────────────────────────────────────────────────
LAYER 4 — OUTPUT SURFACES
  pkg/gpumon/prometheus.go    :9090/metrics  (PrometheusExporter — every loxilb_agent_*)
  pkg/gpumon/grpc.go          :50051         (GPUHealthService — GetEndpointHealth + QueryCapacity)
  pkg/healthz/handlers.go     :9090/healthz, :9090/readyz  (Phase 6 PROD-02)
  pkg/mcp/                    :8888          (Model Context Protocol, optional)

LAYER 3 — GO ORCHESTRATOR (every userspace concern)
  pkg/gpumon/monitor.go       — GPUMonitor.Start, collectAndProcess loop (every 5s default)
  pkg/drivers/registry.go     — driver registry (RWMutex+map per plugin name)
  pkg/drivers/nvidia/         — NVIDIA driver implementation (THE first plugin)
    ├─ nvml_linux.go          — NVML poll loop (Path B)
    ├─ cuda_uprobe.go         — eBPF CUDA uprobe attach/read (Path A)
    ├─ kernel_symbolizer.go   — demangle libcudart kernel addrs → readable names
    ├─ kernel_topk_lru.go     — bounded top-K LRU per PID (cardinality discipline)
    └─ vllm_marker_monitor*.go — vLLM marker uprobe attach/read (Path C)
  pkg/probes/registry.go      — probe registry (sibling to drivers)
  pkg/probes/{sched,mem,thermal} — Phase 7 reference ProbeProviders
  pkg/commonmon/              — Tier-1 TCP/network kprobe monitor
  pkg/aimon/vllm/             — vLLM marker ringbuf consumer (push model)
  pkg/healthz/                — /healthz, /readyz handlers
  options/                    — config layer (CLI > env > YAML > default precedence, SIGHUP reload)

LAYER 2 — eBPF ↔ Go BRIDGE
  bpf2go generated:           cudaTrace_bpfel.go, vllmMarker_bpfel.go, etc.
                              (one `go:generate` directive per .bpf.c)
  CGO:                        gpu-ebpf/kernel/gpu_libdp.c → libgpudp.a → linked into agent
  NVML:                       NVIDIA/go-nvml, runtime dlopen of libnvidia-ml.so.1 (no compile-time dep)

LAYER 1 — KERNEL eBPF (C → BPF bytecode → loaded into kernel)
  gpu-ebpf/programs/cuda_runtime_trace.bpf.c  — 23 uprobes on libcudart.so (Path A)
  gpu-ebpf/programs/vllm_marker_uprobe.bpf.c  — 21 uprobes on libvllm_markers.so (Path C)
  gpu-ebpf/programs/vllm_hello_trace.bpf.c    — single hello-world uprobe (Path C smoke test)
  gpu-ebpf/programs/network_kprobe.bpf.c      — TCP send/recv kprobes (Tier-1 network)
  gpu-ebpf/programs/network_sockops.bpf.c     — sockops cgroup hooks (Tier-1 network)
  pkg/probes/scheduler/*.bpf.c, memory/*.bpf.c, thermal/*.bpf.c (Phase 7 MON-01/02/03)
─────────────────────────────────────────────────────────────────────────────────────
                                                    ▲ uprobes / kprobes attach here
                                                    │
                            ┌───────────────────────────────────────────────┐
                            │  Target process: vLLM (python3 -m vllm ...)   │
                            │  - libcudart.so loaded (always)               │
                            │  - libvllm_markers.so loaded ONLY IF vLLM is   │
                            │    patched to call into it (see §3)            │
                            │  - GPU work via CUDA Runtime API + CUDA Graphs│
                            └───────────────────────────────────────────────┘
```

The agent itself runs as a **Docker container** on each GPU node (Phase 8 D-03), launched with:

```bash
docker run -d --name gpu-agent \
  --gpus all --privileged --cap-add SYS_ADMIN \   # Wave 1-5: privileged mode
  --network host --pid host \                      # Required for /proc/<pid>/maps cross-process visibility
  -v /sys/kernel/debug:/sys/kernel/debug \         # tracefs (for kprobe events + bpf_printk)
  -v /sys/fs/bpf:/sys/fs/bpf \                    # bpffs (for pinned maps if needed)
  -v /lib/modules:/lib/modules:ro \               # kernel headers / BTF
  loxilb/ebpf-agent:latest \
  --log-level=info --prometheus-addr=:9090
```

Wave 6 swaps `--privileged --cap-add SYS_ADMIN` for `--cap-add BPF --cap-add PERFMON --cap-add NET_ADMIN --cap-add SYS_PTRACE` to prove the least-privilege capability set that Phase 10 K8S-07's DaemonSet will inherit verbatim.

---

## 2. The three observation paths

| Path | What it sees | Where it attaches | **Requires app modification?** | Phase 8 wave that exercises it |
|---|---|---|---|---|
| **A. CUDA Runtime uprobes** | All CUDA Runtime API calls — every `cudaMalloc/Free`, `cudaMemcpy`, `cudaLaunchKernel/cudaGraphLaunch`, sync points | uprobes on `libcudart.so` symbols in any process that loads CUDA | **NO** — works on stock `vllm/vllm-openai:v0.17.0` | Waves 1, 2, 3, 4 |
| **B. NVML polling** | Device-level: temperature, power, clock freqs, ECC errors, throttling, per-PID GPU memory | Userspace `nvml.Init()` via go-nvml dlopen | **NO** — no probe attached at all | Waves 1, 2, 4, 5 |
| **C. vLLM marker uprobes** | Inference-phase semantics: schedule/prefill/decode/forward/attention/sample/KV-cache boundaries with request-id correlation | uprobes on `vllm_mark_*` symbols in `libvllm_markers.so` | **YES** — vLLM Python source must call `markers.mark_*()` at the patch sites | Deferred to v1.1 (see §5) |

The three paths feed the orchestrator independently. Path A and Path B together produce **every metric in the Phase 1 gRPC golden fixture**. Path C is the cross-layer correlation bonus (it lets you say "this `cudaLaunchKernel` happened during the prefill phase of request UUID-XYZ").

---

## 3. Path A deep dive — CUDA uprobes (the load-bearing path)

This is what gets you observability for ~80% of what the agent does. **No vLLM source modification needed.**

### 3.1 What gets hooked

The agent's eBPF program `gpu-ebpf/programs/cuda_runtime_trace.bpf.c` attaches uprobes/uretprobes to these 23 symbols in `libcudart.so`:

**Memory operations (KV cache lifecycle, tensor allocs):**
- `cudaMalloc`, `cudaMallocAsync`, `cudaMallocHost`
- `cudaFree`, `cudaFreeAsync`, `cudaFreeHost`
- `cudaMemcpy`, `cudaMemcpyAsync` (with byte counts + direction)
- `cudaMemset`, `cudaMemsetAsync`
- `cudaMemGetInfo`

**Kernel launches — four families, all hooked:**
- `cudaLaunchKernel` + `cudaLaunchKernel_ptsz` (legacy + PyTorch per-thread-stream variant)
- `cudaLaunchKernelExC` + `cudaLaunchKernelExC_ptsz` (CUDA 11.6+ extended launch)
- `__cudaLaunchKernel` + `__cudaLaunchKernel_ptsz` (PyTorch's internal C++ wrapper)
- **`cudaGraphLaunch` + `cudaGraphLaunch_ptsz`** ← **the vLLM v1 decode path**

**Synchronization points (used to close out pending launches):**
- `cudaDeviceSynchronize` (entry + exit)
- `cudaStreamSynchronize` (entry + exit)
- `cudaEventSynchronize` (entry + exit)

**Device context:**
- `cudaSetDevice` (track per-thread current device)

### 3.2 Why CUDA Graphs matter for vLLM

**This is the single most important fact for reading Wave 2 output:**

vLLM v1 (and vLLM ≥ 0.6 generally) captures the entire **decode iteration** as a CUDA Graph and replays it as **one `cudaGraphLaunch` call** instead of N individual `cudaLaunchKernel` calls. The default is `enforce_eager=False` which enables graph capture.

This means in a real vLLM workload:

| Phase | Path A observation |
|---|---|
| **Cold-start / first request** | Many `cudaLaunchKernel` calls (graph capture in progress) — high counter delta |
| **Prefill phase** (subsequent requests) | `cudaLaunchKernel` + `cudaLaunchKernelExC` — moderate counter delta |
| **Decode phase** (subsequent requests) | Almost entirely `cudaGraphLaunch` — `cudaLaunchKernel` counter barely moves |
| **KV cache alloc/free** | `cudaMalloc`/`cudaFree` deltas correlate to block alloc/free |

**If Wave 2 shows `cudaLaunchKernel_thread_execution_count > 0` but the metric stops climbing after the first request**, that's not a bug — that's vLLM correctly using CUDA Graphs. We need to also assert `cudaGraphLaunch` activity. See §6.2 for the Wave 2 assertion fix.

### 3.3 How the agent discovers libcudart's actual path

vLLM doesn't use a customized libcudart — it uses standard CUDA Runtime. **But** the path can be anywhere depending on how vLLM was installed:

| Install method | libcudart.so location |
|---|---|
| `nvidia/cuda` base image (`vllm/vllm-openai:v0.17.0`) | `/usr/local/cuda-12.X/lib64/libcudart.so.12` |
| PyTorch pip wheel with bundled CUDA | `/usr/local/lib/python3.X/site-packages/nvidia/cuda_runtime/lib/libcudart.so.12` |
| System CUDA toolkit | `/usr/lib/x86_64-linux-gnu/libcudart.so.12` |
| Host-installed CUDA toolkit | `/usr/local/cuda/lib64/libcudart.so` (symlinked) |

The agent's `pkg/drivers/nvidia/cuda_uprobe.go:findCUDARuntimeLibrary` resolves the path via a **3-tier search:**

1. **Tier 1 — explicit override** from `opts.CUDALibPaths` (CLI/YAML config)
2. **Tier 2 — built-in search list** from `opts.Paths.CUDALibSearchPaths`:
   ```
   /usr/local/cuda-12.6/lib64/libcudart.so       (CUDA 12.6 primary)
   /usr/local/cuda-12.6/lib64/libcudart.so.12
   /usr/local/cuda-12/lib64/libcudart.so          (CUDA 12.x generic)
   /usr/local/cuda-12/lib64/libcudart.so.12
   /usr/local/cuda-11/lib64/libcudart.so          (CUDA 11.x)
   /usr/local/cuda/lib64/libcudart.so             (generic symlink)
   /usr/lib/x86_64-linux-gnu/libcudart.so         (system)
   /usr/lib64/libcudart.so
   ```
3. **Tier 3 — `/proc/<pid>/maps` scan**: walk every PID in `/proc`, read its `maps` file, regex-match `libcudart\.so[.\d]*`, return the first hit. Requires `hostPID:true` on the agent container (which Phase 8 D-03 sets).

**Practical implication for the Phase 8 testbed:**
- vllm/vllm-openai:v0.17.0 container has libcudart at `/usr/local/cuda-12.X/lib64/libcudart.so.12`
- The agent container has its own root filesystem and may not have CUDA installed at the same paths
- Tier-3 `/proc/<pid>/maps` discovery handles this — when vLLM starts, the agent finds vLLM's libcudart via procfs

**One subtlety to watch in Wave 2 logs:** the agent logs the resolved path as

```
[CUDA-UPROBE] Found CUDA runtime from running process path=/usr/local/cuda-12.X/lib64/libcudart.so.12
```

If you see `Found CUDA runtime at standard path` instead, the agent matched Tier 2 (which is a path inside the agent's own container if it has CUDA installed there) — uprobe attachment may fail if the inode doesn't match the one vLLM loaded. The fix is to point `opts.CUDALibPaths` explicitly at vLLM's path via the `--cuda-lib-paths` CLI flag, or rely on Tier 3.

### 3.4 End-to-end trace of one `cudaLaunchKernel`

```
TIME 0 — vLLM process, userspace
   torch model forward → cuda kernel launch:
   cudaLaunchKernel(qwen_attention_kernel, gridDim, blockDim, args, sharedMem, stream)
        │
        │ uprobe attached here:
        │   SEC("uprobe/cudaLaunchKernel") in cuda_runtime_trace.bpf.c
        ▼

TIME 1 — Kernel space, eBPF program runs (~50 ns)
   pid_tgid       = bpf_get_current_pid_tgid()
   kernel_addr    = PT_REGS_PARM1(ctx)        // first arg = func pointer
   ts             = bpf_ktime_get_ns()
   bpf_map_update(&pending_launches, key=(pid,tid,stream), value=(kernel_addr,ts))
   bpf_map_update(&kernel_agg,       key=(pid,kernel_addr), value++)
   bpf_ringbuf_submit(event{pid, kernel_addr, ts, op=LAUNCH})
        │
        ▼

TIME 2 — cudaLaunchKernel returns to vLLM (total uprobe overhead ~80 ns)

TIME 3 — Later, vLLM calls cudaStreamSynchronize(stream)
   uprobe SEC("uprobe/cudaStreamSynchronize") fires
   eBPF looks up pending_launches by (pid,tid,stream)
   For matching pending launch: duration = ts_now - launch_ts
   bpf_map_update(&kernel_agg, key=(pid,kernel_addr), exit_time=ts_now)
   bpf_ringbuf_submit(event{pid, kernel_addr, duration, op=LAUNCH_CLOSED})
        │
        ▼

TIME 4 — Userspace, agent's ringbuf reader goroutine
   pkg/drivers/nvidia/gpuebpf_linux.go: poll(ringbuf_fd) → readEvent()
   Resolve kernel_addr → readable name via symbolizer
     - Read /proc/<pid>/maps to find libcudart base address for that PID
     - Compute file offset = kernel_addr - base
     - Use kernel_symbolizer.go's intrusive LRU (bounded 4×K=512 per PID)
     - Demangle via ianlancetaylor/demangle → "qwen_attention_kernel<...>"
   Update top-K LRU per PID (kernel_topk_lru.go) — K=128 by default
     - Above K: roll up into "other" bucket
        │
        ▼

TIME 5 — Collection cycle (every MetricsInterval=5s)
   GPUMonitor.collectAndProcess():
     - for each driver in driversReg.GetAll():        // Phase 7 SC-3
         stats = driver.GetDeviceStats(devID)
         if d, ok := driver.(DeviceProcessMetrics); ok:
           procMetrics = d.GetProcessMetrics()        // Phase 7 D-09
     - exporter.UpdateKernelMetrics(kernelHistogram)
        │
        ▼

TIME 6 — pkg/gpumon/prometheus.go
   For each {pid, kernel_name} sample:
     if processGuard.Allow(pid, podName):              // Phase 6 PROD-04 LRU
       kernelExecutionTime.WithLabelValues(pid, kernel_name).Observe(duration_s)
       kernelThreadExecutionCount.WithLabelValues(pid, kernel_name).Inc()
     else:
       agent_errors_total{component="cardinality"}++
        │
        ▼

TIME 7 — Prometheus scrape (every 15s, configurable)
   GET /metrics on :9090 returns:
     loxilb_agent_kernel_execution_time_seconds_bucket{pid="42",kernel_name="qwen_attention_kernel",le="0.005"} 12
     loxilb_agent_kernel_thread_execution_count{pid="42",kernel_name="qwen_attention_kernel"} 1027
     loxilb_agent_kernel_thread_exit_time_ns{pid="42",kernel_name="qwen_attention_kernel"} 1731234567000
     loxilb_agent_device_monitoring_enabled 1     ← THE honesty signal (Phase 2.1 METRICS-01d)
```

**`device_monitoring_enabled = 1` is the critical Wave 1 signal.** It returns 1 only if (a) BPF object loaded AND (b) ≥1 launch-variant uprobe attached AND (c) ≥1 sync-variant uprobe attached. Anything else returns 0. So `1` proves the eBPF subsystem is healthy end-to-end.

---

## 4. Path B deep dive — NVML polling (always works, no probes)

go-nvml dlopens `libnvidia-ml.so.1` and polls every `NVMLPollingInterval` (default 1s). Produces:

**Device-level metrics (`gpu_*` family):**
- `gpu_temperature_celsius{device_id, device_name}`
- `gpu_power_usage_milliwatts{device_id, device_name}`
- `gpu_memory_total_bytes` / `gpu_memory_used_bytes` / `gpu_memory_free_bytes`
- `gpu_utilization_percent` / `gpu_memory_utilization_percent`
- `gpu_clocks_throttle_reasons` (bitmask — see Phase 3 nvml_linux.go for the 5 active-throttling reasons)
- `gpu_ecc_errors_corrected_total` / `gpu_ecc_errors_uncorrected_total`

**Per-process metrics (NVML's authoritative source — survives PyTorch virtual memory inflation):**
- `process_gpu_memory_allocated_bytes{pid, process_name, pod_name, namespace, device_id}`

**Phase 7 sub-interface gating (D-09):**
The Phase 7 plugin architecture made GPU thermals, ECC, and process-metrics into **optional sub-interfaces** that the NVIDIA driver implements but a future AMD driver might not. Path B's metric availability is gated on type-assertion checks:
```go
if d, ok := drv.(drivers.DeviceThermals); ok {  // throttling factor
    state, _ := d.GetThrottlingState()
    score.Throttling = state.IsThrottling
}
```
For NVIDIA: all three sub-interfaces are implemented → full health-score breakdown. For a hypothetical AMD driver missing ECC support, the agent renormalizes weights deterministically (Phase 7 D-15) so health score stays comparable.

**Path B's role in the testbed:** every Phase 8 wave depends on it because it has zero attach requirements. If NVML fails (driver missing, no GPU detected), Path B degrades cleanly per Phase 3 DEP-01 D-02 (graceful boot) — agent stays alive, `gpu_*` metrics stay at 0 — and Wave 5 explicitly tests this with `fault_mask_nvml`.

---

## 5. Path C deep dive — vLLM markers (the path that needs vLLM modification)

### 5.1 The marker library is not LD_PRELOAD interception — it's a GPS beacon

This is the part everyone misunderstands. Look at `ai-framework-markers/vllm/vllm_markers.c`:

```c
void __attribute__((noinline, used))
vllm_mark_prefill_start(uint64_t request_id_high,
                        uint64_t request_id_low,
                        uint32_t num_tokens) {
    (void)request_id_high;
    (void)request_id_low;
    (void)num_tokens;
    __asm__ __volatile__("" ::: "memory");
}
```

That's the entire function. **It does nothing.** Its only purpose: be a stable symbol with a fixed address so the kernel can hang a uprobe on it. `noinline` + `used` + the memory barrier prevent the compiler from optimizing it away.

For the eBPF program's `SEC("uprobe/vllm_mark_prefill_start")` to fire, **somebody has to call `vllm_mark_prefill_start(...)` from vLLM.** The arguments (request_id, num_tokens) sit in `rdi/rsi/rdx` registers when the call happens — that's exactly what the eBPF uprobe reads via `bpf_get_func_arg`.

### 5.2 What "modifying vLLM" actually looks like

`docs/VLLM_PROBE/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md` documents 4 patch sites in vLLM Python source:

| File | Hook function | Markers added |
|---|---|---|
| `vllm/v1/core/sched/scheduler.py` | `Scheduler.schedule()` | `mark_schedule_start/end`, `mark_request_preempt` |
| `vllm/v1/worker/gpu_model_runner.py` | `GPUModelRunner.execute_model()` | `mark_prefill_start/end`, `mark_decode_start/end`, `mark_forward_start/end` |
| `vllm/v1/sample/sampler.py` | `Sampler.forward()` | `mark_sample_start/end` |
| `vllm/v1/core/kv_cache_manager.py` | `allocate_slots()`, `free()` | `mark_kv_cache_alloc/free/hit` |

Each patch site is a 3–10 line addition that imports the markers module and calls into it. The library itself (`libvllm_markers.so`) is just the no-op symbol set.

### 5.3 What happens if vLLM is unmodified (Phase 8 v1.0 default)

**Stock `vllm/vllm-openai:v0.17.0` does NOT contain those `markers.mark_*()` calls.** Upstream vLLM hasn't merged them.

When the agent starts and the vLLM container is also running:
1. The agent's `pkg/aimon/vllm/vllm_marker_monitor.go` scans `/proc/<pid>/maps` looking for `libvllm_markers.so`.
2. If `libvllm_markers.so` is **not** loaded by vLLM (default case): the monitor logs `No vLLM process with marker library found` and idles. No uprobes attached. **Agent stays alive, no `vllm_*` metrics emitted.** Phase 7 D-06 degrade-and-continue applies.
3. If `libvllm_markers.so` **is** loaded (e.g., LD_PRELOAD) but vLLM never calls into it: the monitor attaches all 21 uprobes successfully, logs `Attached 21 uprobes to PID N`, but the uprobes never fire because no Python code calls `markers.mark_*`. **Agent stays alive, no `vllm_*` metrics emitted, no errors.**

This means **Phase 8 with stock vLLM cleanly validates that the agent gracefully handles the absence of Path C.** That itself is a contract worth proving — and Wave 5 of the failure-mode harness can explicitly test it.

### 5.4 Three options for actually exercising Path C

| Option | How | Effort | Pros | Cons |
|---|---|---|---|---|
| **A — Skip Path C** (Phase 8 default) | docker pull stock `vllm/vllm-openai:v0.17.0` | Zero | Cheapest, fastest, 80% of agent surface validated | `vllm_*` metrics stay 0; Path C marker subsystem unvalidated on hardware in v1 |
| **B — Runtime monkey-patch overlay** ✅ implemented at `cicd/loxilb-ebpf-agent-aws-validation/markers_overlay/` | Bind-mount `libvllm_markers.so` + `markers_overlay.py` + `sitecustomize.py` into the vLLM container; a Python `MetaPathFinder` lazy-patches `Scheduler.schedule`, `execute_model`, `Sampler.forward`, `KVCacheManager.allocate_slots/free` with marker-emitting wrappers | Opt-in via `VLLM_MARKERS_OVERLAY_ENABLED=true` env var; ~1h re-target on each vLLM minor version | No fork, no custom image, opt-in only; every wrapper try/excepted — silently degrades on signature mismatch without breaking vLLM | Fragile vs. vLLM internal API changes — affected metric category goes silent (not a crash, but easy to miss) |
| **C — Custom vLLM image** | `FROM vllm/vllm-openai:v0.17.0`, apply a `.patch` to vLLM site-packages, rebuild as `netlox/vllm-with-markers:v0.17.0`, push to GHCR | ~2 days initial, ~half-day per vLLM upgrade | Pinned, stable, clearly reproducible, version-traceable | New artifact to maintain, GHCR pipeline, breaks on every vLLM upgrade |

**Phase 8 default: Option A.** Reasoning:
1. The phase contract is "prove what exists on real GPU hardware." Paths A + B are 80% of the agent and they're load-bearing.
2. The marker monitor's contract — that it doesn't crash when no marker events fire — is testable on Wave 5 (failure-mode harness) without Path C activity.

**Option B is implemented and available**: set `VLLM_MARKERS_OVERLAY_ENABLED=true` on `run-aws-cicd.sh` (or invoke `./deploy-markers.sh` + re-run `./deploy-vllm.sh` on an existing testbed). The pipeline runs `deploy-markers.sh` between `deploy-vllm.sh` and `deploy-agent.sh`, builds `libvllm_markers.so` locally from `ai-framework-markers/vllm/`, scps to each GPU node at `/opt/vllm-markers/`, restarts vLLM containers with the overlay bind-mounts, and Wave 2 swaps assertion 2.6 to require `loxilb_agent_vllm_*` metrics > 0 + adds 2.7 to assert the overlay successfully installed inside the vLLM container. See `cicd/loxilb-ebpf-agent-aws-validation/markers_overlay/README.md` for the version-compatibility matrix.

**Option C deferred to v1.1** alongside the K8S-02 InitContainer reference work, where marker library distribution + injection lifecycle is the focus.

---

## 6. Health-score → loxilb routing decision (the Wave 4 mechanism)

### 6.1 The score computation

`pkg/gpumon/health_score.go:CalculateHealthScoreFromMetrics` runs every collection cycle. Weights (Phase 7 D-15):

```
overall_score = 0.25 × temperature_factor
              + 0.30 × available_memory_factor
              + 0.20 × utilization_factor
              + 0.15 × throttling_factor      (only if DeviceThermals subinterface available)
              + 0.10 × ecc_factor             (only if DeviceECC subinterface available)
```

Each factor is normalized to `[0, 1]` where 1.0 = best:
- **temperature_factor**: `1.0 - clamp((temp - 30) / (95 - 30), 0, 1)` — 30°C is perfect, 95°C is zero
- **memory_factor**: `mem_free / mem_total`
- **utilization_factor**: `1.0 - (util / 100)`
- **throttling_factor**: `0.0` if any throttle reason active, else `1.0`
- **ecc_factor**: based on corrected/uncorrected error rate over recent window

**Deterministic renormalization** (Phase 7 D-15): if a driver doesn't implement DeviceThermals or DeviceECC, the missing weight is redistributed proportionally across active weights. NVIDIA implements both, so on the testbed all 5 factors fire.

### 6.2 Recommendation rules

```go
// pkg/gpumon/health_score.go:generateRoutingRecommendation
if throttling {
    return "DO_NOT_ROUTE"      // hard cut — throttling is unsafe regardless of score
}
if score >= 0.7  return "ROUTE_HERE"
if score >= 0.4  return "AVOID"
otherwise         return "DO_NOT_ROUTE"
```

### 6.3 Wave 4 mechanic

1. Wave 4 calls `agent_grpc_health 1` → returns `{"recommendation": "ROUTE_HERE", "overall": 0.85, ...}` (idle l3ep1)
2. `start_gpu_burn 1 180` runs the `oguzpastirmaci/gpu-burn` container on l3ep1 for 180s — pushes A10G utilization to 100% and temperature toward 80–85°C
3. After 30 seconds (~6 collection cycles at 5s default), the agent's health score on l3ep1 drops:
   - temperature_factor: ~0.20 (80°C → factor = 1 − (80−30)/65 = 0.23)
   - utilization_factor: ~0.0
   - memory_factor: still ~0.85 (gpu-burn doesn't allocate much memory)
   - score: ~ 0.25×0.23 + 0.30×0.85 + 0.20×0.0 + ... ≈ 0.35
4. Recommendation flips: `score < 0.4` → `AVOID` (or `DO_NOT_ROUTE` if A10G enters thermal throttle)
5. Wave 4 asserts: `grpcurl GetEndpointHealth | jq -r .recommendation` in `{"AVOID","DO_NOT_ROUTE"}`

**If this assertion passes**, the entire agent → loxilb integration story is proven end-to-end on real hardware. That is v1's whole value proposition.

---

## 7. The gRPC contract — what loxilb actually consumes

`pkg/gpumon/grpc.go` exposes two RPCs over JSON-over-gRPC on `:50051`:

**`GetEndpointHealth(req) → resp`** — health snapshot per device or aggregate. Used for routing decisions.
```json
{
  "endpoint_ip": "172.31.97.21",
  "overall_health": 0.82,
  "recommendation": "ROUTE_HERE",
  "device_count": 1,
  "throttling": false,
  "factors": {
    "temperature": 0.75,
    "memory": 0.90,
    "utilization": 0.65,
    "throttling": 1.0,
    "ecc": 1.0
  },
  ...
}
```

**`QueryCapacity(req) → resp`** — current available capacity. Used for placement decisions.
```json
{
  "endpoint_ip": "172.31.97.21",
  "free_memory_bytes": 14300000000,
  "utilization_percent": 35.2,
  "active_processes": 3,
  ...
}
```

The exact JSON schema is **pinned by Phase 1 TEST-00 golden fixtures** at `testdata/golden/grpc_GetEndpointHealth.json` and `testdata/golden/grpc_QueryCapacity.json`. **The Phase 8 testbed must NOT regress these schemas.** Wave 1 runs `golden_schema_check` against both RPCs to enforce this.

---

## 8. What Phase 8 waves actually validate

| Wave | Path A | Path B | Path C | Health score | gRPC schema | What breaks if it fails |
|---|---|---|---|---|---|---|
| **0** Build gate | — | — | — | — | — | Phase 1–7 cleanup work has hidden Linux-only break |
| **1** Standalone | ✓ attach | ✓ poll | n/a | ✓ idle scores | ✓ schema | Agent contract on bare HW |
| **2** vLLM workload | ✓ fire (kernel + graph) | ✓ active load | n/a (stock vLLM) | ✓ live updates | — | CUDA uprobes don't fire — wrong path or stale agent code |
| **3** Multi-node 1P+1D | ✓ both nodes | ✓ both nodes | — | ✓ per-node | — | Cross-node interference; namespacing bug |
| **4** loxilb routing | ✓ kernel | ✓ thermal | — | ✓ flips under burn | ✓ live | The agent→loxilb integration story |
| **5** Failure modes | ✓ degrade | ✓ NVML mask | n/a | — | — | Phase 3/6/7 graceful-degradation contracts |
| **6** CAP_BPF | ✓ attach without --privileged | ✓ poll without --privileged | — | — | — | K8S-07 manifest capability set |

If you're running the testbed and trying to interpret a result: cross-reference the wave to this table to figure out what's being measured.

---

## 9. References

- **Phase 8 context:** `.planning/phases/08-testbed-validation/08-CONTEXT.md`
- **Testbed runner:** `cicd/loxilb-ebpf-agent-aws-validation/`
- **Operator-facing wave guide:** `cicd/loxilb-ebpf-agent-aws-validation/VALIDATION_GUIDE.md`
- **Phase 10 feedback bridge:** `.planning/phases/08-testbed-validation/PHASE-10-FEEDBACK.md`
- **Phase 7 plugin architecture context:** `.planning/phases/07-plugin-architecture/07-CONTEXT.md`
- **Phase 6 production hardening context:** `.planning/phases/06-production-hardening/06-CONTEXT.md`
- **CUDA probe internals:** `docs/CUDA_PROBE/01_PHASE1_CPU_RUNTIME_TRACING.md`
- **vLLM marker instrumentation plan:** `docs/VLLM_PROBE/VLLM_PRODUCTION_INSTRUMENTATION_PLAN.md`
- **Marker library source:** `ai-framework-markers/vllm/vllm_markers.c`
- **eBPF programs:** `gpu-ebpf/programs/cuda_runtime_trace.bpf.c`, `vllm_marker_uprobe.bpf.c`
- **TEST-00 golden fixtures:** `testdata/golden/grpc_*.json`

---

*Architecture reference for Phase 8 — Testbed Validation & Hardening*
*Last updated: 2026-05-15*
