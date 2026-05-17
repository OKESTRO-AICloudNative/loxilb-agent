---
id: MOC-probes
title: Probes — Map of Content
type: moc
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related: []
tags: [probe]
sources: []
phase_introduced: 9.5
---

# Probes — Map of Content

The probe hub. This MOC links every probe-related note: the CUDA uprobe set
in the NVIDIA driver, the vLLM marker monitor, the scheduler / memory /
thermal reference probes, the common-probe network monitor, and the kernel
symbolizer / top-K LRU helpers. Developers find probe internals, BPF map
schemas, and attach surfaces. Users find the metrics each probe emits and
the per-probe troubleshooting flows.

## For developers

Probe implementations, attach surfaces, and BPF map schemas.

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

Probe-related APIs and metrics:

<!-- WAVE-2-INSERT cluster-5 -->
_(empty — populated by plan 9.5-05)_

## For users

Per-probe troubleshooting playbooks and probe-related decisions.

<!-- WAVE-2-INSERT cluster-7 -->
_(empty — populated by plan 9.5-07)_

## Conventions

See [[CONVENTIONS]] for the frontmatter schema, link rules, tag taxonomy, and
source-citation discipline this wiki follows.
