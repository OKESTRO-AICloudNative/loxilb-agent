---
id: MOC-developer
title: Developer — Map of Content
type: moc
audience: [developer]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [concept]
sources: []
phase_introduced: 9.5
---

# Developer — Map of Content

The developer's entry point into the wiki. This MOC links every note relevant
to contributors building or extending the agent — architecture concepts,
probe internals, driver internals, API contracts, integration surfaces,
troubleshooting playbooks, and how-tos for adding new probes / drivers /
metrics. Notes are grouped by cluster; within each cluster, follow the
`[[wikilinks]]` to dive into specific topics.

## Notes

### Architecture and concepts

<!-- WAVE-2-INSERT cluster-2 -->
- [[architecture-overview]] — three-layer architecture (kernel eBPF → Go control plane → integrations)
- [[three-data-sources]] — eBPF + NVML + Kubernetes data fusion
- [[ebpf-data-plane]] — the 5 BPF programs and shared headers
- [[go-control-plane]] — GPUMonitor orchestrator and main.go runAgent
- [[cgo-bridge-pattern]] — Go ↔ C bridge in pkg/drivers/nvidia/gpuebpf_linux.go
- [[per-cpu-map-aggregation]] — ebpf.PossibleCPU() pattern for per-CPU map reads (BUG-01)
- [[ringbuf-streaming]] — kernel-to-userspace push model for decoded events
- [[plugin-architecture]] — Phase 7 DeviceDriver + ProbeProvider plugin model
- [[driver-interface]] — DeviceDriver 5 core methods + 3 optional sub-interfaces
- [[probe-provider-interface]] — ProbeProvider 6 methods + Sink + Event
- [[driver-registry]] — RWMutex-guarded driver registry with degrade-and-continue
- [[probe-registry]] — sibling registry for probes (Load/Attach/Start lifecycle)
- [[plugin-lifecycle]] — Initialize / Load / Attach / Start / Stop state machine
- [[degrade-and-continue]] — Phase 7 D-06 failure policy
- [[health-score-algorithm]] — weighted-sum composite GPU routing score
- [[health-score-renormalization]] — Phase 7 D-15 deterministic W'[t]=W[t]/Σ_active
- [[event-correlator-slim]] — Phase 8.5 ~100-LOC vLLM lifecycle counter
- [[metrics-registry]] — central Prometheus registration for vLLM lifecycle and phase metrics
- [[options-config-loading]] — Options schema + CLI > env > YAML > default merge
- [[sighup-reload-allowlist]] — Phase 5 CONF-06 8-key safe-reload allow-list
- [[startup-banner]] — single slog.Info("effective_configuration", ...) emit
- [[graceful-shutdown-errgroup]] — Phase 3 DEP-03 bounded 10s shutdown via errgroup
- [[atomic-pointer-options-snapshot]] — lock-free live config snapshot via atomic.Pointer[Options]
- [[linux-stub-pattern]] — //go:build linux paired with //go:build !linux stub
- [[test-seam-discipline]] — Phase 9.1 canonical seams for hermetic unit tests

### Probes

<!-- WAVE-2-INSERT cluster-3 -->
- [[scheduler-probe]] — Phase 7 MON-01 scheduler ProbeProvider (finish_task_switch kprobe)
- [[scheduler-bpf-hooks]] — SEC handler reference for `pkg/probes/scheduler/scheduler.bpf.c`
- [[memory-probe]] — Phase 7 MON-02 memory probe (oom_kill_process kprobe)
- [[memory-bpf-hooks]] — SEC handler reference for `pkg/probes/memory/memory.bpf.c`
- [[thermal-probe]] — Phase 7 MON-03 thermal probe (thermal_zone_trip kprobe)
- [[thermal-bpf-hooks]] — SEC handler reference for `pkg/probes/thermal/thermal.bpf.c`
- [[network-probe]] — Phase 1 pre-plugin commonmon TCP/socket-ops monitor
- [[network-tcp-hooks]] — 8 TCP kprobes + sockops handler enumeration
- [[cuda-uprobe-monitor]] — CUDA runtime uprobe orchestrator (allocation/copy/sync/launch tracking)
- [[cuda-uprobe-attach-set]] — reference table of the 35 attached CUDA functions
- [[cuda-launch-sync-pairing]] — launch/sync pairing protocol producing `kernel_execution_time_seconds`
- [[cuda-graph-launch-tracking]] — `cudaGraphLaunch` handlers for vLLM warmed-graph replay
- [[vllm-marker-monitor]] — vLLM marker monitor (21 SEC handlers, per-PID uprobe attach)
- [[vllm-marker-attach-set]] — reference table of the 21 vLLM marker functions
- [[vllm-marker-reconnect]] — Phase 9.1 reconnect-logic redesign (factory pattern + ringbufReconnects counter)
- [[vllm-hello-monitor]] — 1-handler verification probe for marker-pipeline preconditions
- [[kernel-symbolizer-lru]] — per-PID func_ptr → demangled-name intrusive LRU
- [[per-pid-topk-lru]] — per-PID K-slot top-K with "full AND new → other" semantics

### Hardware and drivers

<!-- WAVE-2-INSERT cluster-4 -->
- [[hardware/nvidia-driver]] — first DeviceDriver reference impl (NVIDIA) + 3 sub-interfaces
- [[hardware/nvml-interface-injection]] — Phase 9.1-02 test seam on nvmlMonitorImpl
- [[hardware/nvml-graceful-boot]] — Phase 3 DEP-01 D-02 libnvidia-ml.so-absent path
- [[hardware/nvml-throttle-decode]] — 5-row reference table for ClocksThrottleReason* constants
- [[hardware/nvml-ecc-decode]] — ECCStats field semantics + single-NVML-call backing
- [[hardware/nvidia-aux-monitors]] — VLLMCommonMonitors aggregate (vLLM marker/hello + common-probe)
- [[hardware/go-nvml-runtime-dlopen]] — Phase 3 DEP-01 runtime dlopen + build-dep removal
- [[hardware/cuda-lib-discovery]] — 3-tier libcudart.so search path + 7-element CUDALibSearchPaths
- [[hardware/amd-driver-placeholder]] — Phase 7 D-02 doc-only anchor for v2 ROCm DeviceDriver
- [[hardware/intel-driver-placeholder]] — Phase 7 D-02 doc-only anchor for v2 Level-Zero DeviceDriver
- [[howto-add-new-driver]] — 9-step recipe for adding a DeviceDriver plugin
- [[howto-add-new-probe]] — 10-step recipe for adding a ProbeProvider plugin

### APIs and metrics

<!-- WAVE-2-INSERT cluster-5 -->
_(empty — populated by plan 9.5-05)_

### Integrations

<!-- WAVE-2-INSERT cluster-6 -->
_(empty — populated by plan 9.5-06)_

### Troubleshooting and decisions

<!-- WAVE-2-INSERT cluster-7 -->
_(empty — populated by plan 9.5-07)_

### How-tos for contributors

<!-- WAVE-2-INSERT cluster-8 -->
_(empty — populated by plan 9.5-08)_

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
