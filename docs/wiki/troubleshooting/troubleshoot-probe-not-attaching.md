---
id: troubleshoot-probe-not-attaching
title: Probe not attaching
type: troubleshooting
audience: [developer, user]
status: stable
created: 2026-05-17
updated: 2026-05-17
related:
  - "[[troubleshoot-bpf-load-failed]]"
  - "[[troubleshoot-cap-bpf-missing]]"
  - "[[troubleshoot-cuda-lib-not-found]]"
  - "[[cuda-uprobe-monitor]]"
  - "[[plugin-health-gauge]]"
tags: [troubleshooting, ebpf, phase-7]
sources:
  - scripts/diagnose_ebpf_btf.sh
  - manifests/daemonset.yaml:84-90
  - pkg/drivers/nvidia/cuda_uprobe.go:205-275
phase_introduced: 7
---

## Symptom

The agent starts cleanly but `:9090/metrics` reports
`agent_plugin_health{state="failed"} 1` for one or more probes, or the gauge
`device_monitoring_enabled` is 0. Prometheus shows no `cuda_*`, `kernel_*`,
`vllm_*`, `memory_*`, `thermal_*`, or `sched_*` series even though the agent
log line `agent started` appeared.

## Likely cause

The agent succeeded at process bootstrap but failed at the probe-attach step.
The three dominant root causes are (a) the kernel BPF subsystem refused the
program load — usually BTF or verifier failure on a non-CO-RE kernel; (b) the
process lacks Linux capabilities — `CAP_BPF`, `CAP_PERFMON`, or `CAP_SYS_ADMIN`
are not granted, common on K8s pods without an explicit `capabilities.add`
block; (c) for CUDA probes specifically, `libcudart.so` was not discovered, so
the uprobe set had no target to attach to. The `agent_plugin_health` gauge
exposes which probe failed via the `name` label so operators can narrow
quickly (Phase 7 D-07 LRU-bypass design — the gauge is always populated even
under cardinality pressure).

## Diagnostic steps

1. **Check `agent_plugin_health` to identify the failing probe.**
   ```
   curl -s :9090/metrics | grep agent_plugin_health
   ```
   Expected: one row per registered probe with `state` in `{healthy, degraded,
   failed}`. The `name` label identifies which probe to investigate.

2. **Check BPF program load.**
   Run `scripts/diagnose_ebpf_btf.sh` to enumerate the kernel's BTF support,
   `bpf()` syscall reachability, and reasons a non-CO-RE kernel may reject the
   programs. If the script is unavailable in your build, run
   `sudo bpftool prog list | head` — when the agent has loaded BPF programs
   successfully, they appear here tagged `loxilb_agent_*`.

3. **Check Linux capabilities (K8s only).**
   `kubectl describe pod -l app=loxilb-ebpf-agent | grep -A5 capabilities`
   should show `BPF`, `PERFMON`, `SYS_ADMIN`, `NET_ADMIN`, `SYS_PTRACE` in the
   `add:` block. If absent, the DaemonSet manifest needs the standard
   `securityContext.capabilities.add` block (see
   `manifests/daemonset.yaml:84-90`).

4. **Check CUDA library discovery (CUDA probe only).**
   The CUDA uprobe monitor reads `config.CUDARTPath` (see
   `pkg/drivers/nvidia/cuda_uprobe.go:205-275`) then falls back to
   `options.Paths.CUDALibSearchPaths` and `/proc/<pid>/maps` scanning. Look for
   the log line `libcudart not found in any of allCudartPaths` and follow
   [[troubleshoot-cuda-lib-not-found]].

## Fix

Apply the fix matched by the failing diagnostic step: install BTF for the
kernel (or run in a privileged container as a temporary mitigation),
re-deploy with the K8s `capabilities.add` block populated, or set
`agent.cuda.cudart_path` in the agent config (or extend
`agent.paths.cuda_lib_search_paths`) so the runtime library is discovered.
After fixing, restart the agent and confirm `agent_plugin_health{state="failed"}`
returns to 0 and target metric families appear in `:9090/metrics`.

## See also

- [[troubleshoot-bpf-load-failed]] — BPF program load failure deep-dive
- [[troubleshoot-cap-bpf-missing]] — K8s capabilities block fix
- [[troubleshoot-cuda-lib-not-found]] — `libcudart.so` discovery failure
- [[cuda-uprobe-monitor]] — CUDA uprobe orchestrator concept
- [[plugin-health-gauge]] — Phase 7 D-07 `agent_plugin_health` gauge
